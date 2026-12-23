package agents

import (
	"context"
	"strings"

	dv1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/sandboximages"
	si "github.com/evoelsewhere/keelgate/backend/internal/platform/sandboximages/v1alpha1"
)

// sandboxImageRecords is what the catalog reads of the images the tenants declare.
type sandboxImageRecords interface {
	Get(ctx context.Context, tenantID, name string) (*sandboximages.Record, error)
	List(ctx context.Context, tenantID string) ([]sandboximages.Record, error)
}

// SandboxImageCatalog serves a tenant's sandbox images: the ones the platform provides, which are the same in every
// tenant, and the ones the tenant declares. It implements sandboxImageReader. A tenant is passed as its network name, the
// "namespace" the services hold.
type SandboxImageCatalog struct {
	records       sandboxImageRecords
	product       productNamer
	baseImage     string
	bundled       map[string]string
	networkPrefix string
	console       *ConsoleImages
}

// SetConsoleImages lets PrepareImage download the images of the console.
func (c *SandboxImageCatalog) SetConsoleImages(console *ConsoleImages) { c.console = console }

// PrepareImage downloads the image of the console a sandbox is about to start from.
func (c *SandboxImageCatalog) PrepareImage(ctx context.Context, namespace, name string) {
	if c.console != nil {
		c.console.Prepare(ctx, c.tenantOf(namespace), name)
	}
}

// Rows returns the tenant's declared and console images by name.
func (c *SandboxImageCatalog) Rows(ctx context.Context, namespace string) (map[string]sandboximages.Record, error) {
	recs, err := c.records.List(ctx, c.tenantOf(namespace))
	if err != nil {
		return nil, err
	}
	out := make(map[string]sandboximages.Record, len(recs))
	for _, r := range recs {
		out[r.Name] = r
	}
	return out, nil
}

// productNamer is the one brand method the catalog calls.
type productNamer interface {
	ProductName() string
}

// NewSandboxImageCatalog builds a catalog. baseImage is the reference of the base image, and bundled holds the references
// of the other images the platform provides by their key in si.Bundled. A bundled image without a reference is not
// offered.
func NewSandboxImageCatalog(records sandboxImageRecords, networkPrefix string, product productNamer, baseImage string,
	bundled map[string]string,
) *SandboxImageCatalog {
	return &SandboxImageCatalog{records: records, networkPrefix: networkPrefix, product: product, baseImage: baseImage, bundled: bundled}
}

// builtin lists the images the platform provides, described with the product name of the moment.
func (c *SandboxImageCatalog) builtin() []si.SandboxImage {
	product := c.product.ProductName()
	var out []si.SandboxImage
	add := func(name, ref, description string) {
		out = append(out, si.SandboxImage{
			ObjectMeta: dv1.ObjectMeta{Name: name}, Spec: si.Spec{Image: ref, Description: description}, Builtin: true,
		})
	}
	add(si.BaseName, c.baseImage, si.BaseDescription(product))
	for _, b := range si.Bundled {
		if ref := c.bundled[b.Key]; ref != "" {
			add(b.Name, ref, b.Description(product))
		}
	}
	return out
}

func (c *SandboxImageCatalog) tenantOf(namespace string) string {
	return strings.TrimPrefix(namespace, c.networkPrefix)
}

// SandboxImage returns the tenant's image named name, or ErrNotFound.
func (c *SandboxImageCatalog) SandboxImage(ctx context.Context, namespace, name string) (*si.SandboxImage, error) {
	for _, img := range c.builtin() {
		if img.Name == name {
			return &img, nil
		}
	}
	rec, err := c.records.Get(ctx, c.tenantOf(namespace), name)
	if err != nil {
		return nil, err
	}
	if rec == nil {
		return nil, ErrNotFound
	}
	return rec.SandboxImage(), nil
}

// SandboxImages lists the images the tenant may use.
func (c *SandboxImageCatalog) SandboxImages(ctx context.Context, namespace string) ([]si.SandboxImage, error) {
	recs, err := c.records.List(ctx, c.tenantOf(namespace))
	if err != nil {
		return nil, err
	}
	out := c.builtin()
	for _, r := range recs {
		out = append(out, *r.SandboxImage())
	}
	return out, nil
}
