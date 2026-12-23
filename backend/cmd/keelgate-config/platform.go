package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/declared"
	identityclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/identity"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/platformsettings"
)

// platformFailureLogEvery limits the log while the settings cannot be read or written.
const platformFailureLogEvery = time.Minute

// watchPlatformSettings writes the settings of the install saved in the console into the registry until ctx ends. The
// file is written when there are none too, so that a return to the defaults reaches the services. While identity
// cannot be read, the file stays as it is. With platformOut it is written there as well.
func watchPlatformSettings(ctx context.Context, o *options, token declared.TokenSource, logger logging.Logger) {
	if o.identityURL == "" {
		return
	}
	identity := identityclient.NewClient(o.identityURL, logger)
	poll := o.poll
	if poll <= 0 {
		poll = 2 * time.Second
	}
	tick := time.NewTicker(poll)
	defer tick.Stop()
	var logged time.Time
	for {
		err := writePlatformSettings(ctx, identity, token, o.out, o.platformOut)
		switch {
		case err == nil:
			logged = time.Time{}
		case ctx.Err() == nil && time.Since(logged) >= platformFailureLogEvery:
			logged = time.Now()
			logger.Warn(ctx, "cannot project the platform settings", logging.Field{Key: "error", Value: err.Error()})
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// writePlatformSettings writes the settings into each directory that is named. One that fails does not stop the others.
func writePlatformSettings(ctx context.Context, identity *identityclient.Client, token declared.TokenSource, dirs ...string) error {
	bearer, err := token(ctx)
	if err != nil {
		return fmt.Errorf("get platform token: %w", err)
	}
	values, err := identity.PlatformSettings(ctx, bearer)
	if err != nil {
		return err
	}
	data, err := json.Marshal(values)
	if err != nil {
		return fmt.Errorf("encode the platform settings: %w", err)
	}
	var errs []error
	for _, dir := range dirs {
		if dir != "" {
			_, err := declarative.WriteFileAtomic(filepath.Join(dir, filepath.Base(platformsettings.Path)), data, 0o644)
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
