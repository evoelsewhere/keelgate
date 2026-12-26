package inferencegw

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// pricingSource is what the price cache reads: every price row, and a
// fingerprint of the table that changes whenever any of them does. Declared
// here, next to the one component that calls it.
type pricingSource interface {
	LoadAll(ctx context.Context) ([]PricingCatalogEntry, error)
	Version(ctx context.Context) (string, error)
}

// pricingSnapshot is the immutable in-memory projection of model_pricing.
// It is rebuilt on every refresh and swapped atomically.
type pricingSnapshot struct {
	index   *pricingIndex[ModelPricing]
	efforts *pricingIndex[ModelPricing]
	// version is the fingerprint of model_pricing the rows were read at, so the
	// next poll can tell whether another replica changed one.
	version string
}

// DefaultPricingPollInterval is how often another replica's change to a price,
// or a price a discovery or a sync stored, is looked for. The provider
// registry polls the provider store on the same interval.
const DefaultPricingPollInterval = 15 * time.Second

// unreadPricingVersion is the fingerprint recorded when the table did not
// answer, so the next poll that does answer reads as a change.
const unreadPricingVersion = "unread"

// DatabasePricingCache implements PricingCache backed by the model_pricing
// table. The cache is loaded at startup, reloaded when a price changes in the
// database, and refreshed on a fixed interval regardless. All inference request
// path reads are served from the in-memory snapshot with no database I/O.
type DatabasePricingCache struct {
	source   pricingSource
	interval time.Duration
	// poll is how often the fingerprint of model_pricing is read, which is what
	// tells this replica about a price another one changed.
	poll   time.Duration
	logger logging.Logger
	snap   atomic.Pointer[pricingSnapshot]
	// warned holds the provider/model pairs already logged as priced by a
	// fallback row, so a hot route logs once rather than once per request.
	warned sync.Map
	// vendorOf is given to each snapshot. See SetVendorLookup.
	vendorOf func(ProviderName) ProviderName
}

// NewDatabasePricingCache constructs a DatabasePricingCache.
// The source is used for the initial load, the change poll and the refreshes.
// interval is the background refresh period (e.g. 5 * time.Minute).
func NewDatabasePricingCache(source pricingSource, interval time.Duration, logger logging.Logger) *DatabasePricingCache {
	c := &DatabasePricingCache{
		source:   source,
		interval: interval,
		poll:     DefaultPricingPollInterval,
		logger:   logger,
	}
	// Seed with an empty snapshot so Price() never panics before Start().
	c.snap.Store(&pricingSnapshot{index: newModelPricingIndex(nil), efforts: newEffortIndex(nil), version: unreadPricingVersion})
	return c
}

// SetVendorLookup names the vendor whose rows price a provider, "" for none.
// Call it before Start.
func (c *DatabasePricingCache) SetVendorLookup(vendorOf func(ProviderName) ProviderName) {
	c.vendorOf = vendorOf
}

// Start loads the cache immediately and then spawns a background goroutine that
// reloads it when the prices changed in the database and on the configured
// interval regardless. Runs until ctx is canceled.
func (c *DatabasePricingCache) Start(ctx context.Context) {
	if err := c.Refresh(ctx); err != nil {
		c.logger.Warn(ctx, "pricing cache initial load failed — pricing data unavailable until next refresh",
			logging.Field{Key: "error", Value: err.Error()},
		)
	}

	go func() {
		ticker := time.NewTicker(c.interval)
		defer ticker.Stop()
		poll := time.NewTicker(c.poll)
		defer poll.Stop()
		for {
			select {
			case <-ticker.C:
				if err := c.Refresh(ctx); err != nil {
					c.logger.Warn(ctx, "pricing cache refresh failed — retaining previous prices",
						logging.Field{Key: "error", Value: err.Error()},
					)
				}
			case <-poll.C:
				c.reloadIfChanged(ctx)
			case <-ctx.Done():
				return
			}
		}
	}()
}

// reloadIfChanged reloads the prices when a row changed since this snapshot was
// built: an override an admin saved on another gateway replica, a discovery or
// a sync. Reading the fingerprint is one small query, so a replica that nothing
// changed on still never reads the whole table between intervals.
func (c *DatabasePricingCache) reloadIfChanged(ctx context.Context) {
	version, err := c.source.Version(ctx)
	if err != nil {
		c.logger.Warn(ctx, "pricing version not read — retaining the prices in memory",
			logging.Field{Key: "error", Value: err.Error()},
		)
		return
	}
	if version == c.snap.Load().version {
		return
	}
	if err := c.Refresh(ctx); err != nil {
		c.logger.Warn(ctx, "pricing cache refresh failed — retaining previous prices",
			logging.Field{Key: "error", Value: err.Error()},
		)
	}
}

// Price returns the effective pricing for a provider+model pair.
// Returns (ModelPricing{}, false) when the model is not in the catalog.
//
// A Bedrock cross-region profile ID (e.g. "us.anthropic.claude-…") is priced by
// its own row. Without one it falls back to the model's base row, which AWS
// prices below the regional profile, or to another region's row. Either way the
// price may differ from what AWS bills, so the route is logged once.
func (c *DatabasePricingCache) Price(provider ProviderName, modelID string) (ModelPricing, bool) {
	p, match, ok := c.snap.Load().index.Resolve(provider, modelID)
	if ok && match != matchExact && (match == matchRegion || hasRegionPrefix(provider, modelID)) {
		c.warnFallbackPrice(provider, modelID, match)
	}
	return p, ok
}

// ReasoningEfforts implements PricingCache.
func (c *DatabasePricingCache) ReasoningEfforts(provider ProviderName, modelID string) []Effort {
	return effortsOf(c.snap.Load().efforts, provider, modelID)
}

// warnFallbackPrice logs, once per provider and model ID, that a route has no
// pricing row of its own and is priced by a fallback row.
func (c *DatabasePricingCache) warnFallbackPrice(provider ProviderName, modelID string, match priceMatch) {
	if _, seen := c.warned.LoadOrStore(string(provider)+"/"+modelID, struct{}{}); seen {
		return
	}
	// Price has no request context: this is cache state, not a request's log.
	c.logger.Warn(context.Background(), "pricing.route_priced_by_fallback",
		logging.Field{Key: "provider", Value: string(provider)},
		logging.Field{Key: "model_id", Value: modelID},
		logging.Field{Key: "match", Value: match.String()},
	)
}

// Refresh reloads the pricing catalog from the database and atomically replaces
// the in-memory snapshot. If the load fails the previous snapshot is retained.
func (c *DatabasePricingCache) Refresh(ctx context.Context) error {
	// The fingerprint is read before the rows, so a price written during the
	// load reads as a newer version on the next poll rather than being lost.
	version, versionErr := c.source.Version(ctx)
	catalog, err := c.source.LoadAll(ctx)
	if err != nil {
		return err
	}

	priced := make([]ModelPricing, 0, len(catalog))
	for _, e := range catalog {
		mp := ModelPricing{
			Provider:                 e.Provider,
			ModelID:                  e.ModelID,
			InputCostPerMillion:      e.EffectiveInput(),
			OutputCostPerMillion:     e.EffectiveOutput(),
			CacheReadCostPerMillion:  e.EffectiveCacheRead(),
			CacheWriteCostPerMillion: e.EffectiveCacheWrite(),
			ImageInputCost:           e.SyncedImageInputCostPerImage,
			ImageOutputCost:          e.SyncedImageOutputCostPerImage,
			RequestInputCost:         e.SyncedRequestInputCost,
			RequestOutputCost:        e.SyncedRequestOutputCost,
			SecondInputCost:          e.SyncedSecondInputCost,
			SecondOutputCost:         e.SyncedSecondOutputCost,
			AudioInputCostPer1M:      e.SyncedAudioInputCostPer1M,
			AudioOutputCostPer1M:     e.SyncedAudioOutputCostPer1M,
			HasOverride:              e.HasOverride(),
			ReasoningEfforts:         e.ReasoningEfforts,
		}
		priced = append(priced, mp)
	}

	index := newModelPricingIndex(priced)
	index.vendorOf = c.vendorOf
	efforts := newEffortIndex(priced)
	efforts.vendorOf = c.vendorOf
	// A fingerprint that could not be read leaves the snapshot unread, so the
	// next poll that can read one reloads rather than trusting it.
	if versionErr != nil {
		version = unreadPricingVersion
	}
	c.snap.Store(&pricingSnapshot{index: index, efforts: efforts, version: version})
	return nil
}
