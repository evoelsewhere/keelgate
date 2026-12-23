package main

import (
	"github.com/evoelsewhere/keelgate/backend/internal/agents"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/platformsettings"
)

// followEnvironmentSizes returns the sizes of the moment: the configured ones when a rendered file sets them, and
// otherwise the ones saved in the console, with the configured ones without any.
func followEnvironmentSizes(configured agents.EnvironmentSizes, logger logging.Logger) (func() agents.EnvironmentSizes, error) {
	operator, err := platformsettings.OperatorValues()
	if err != nil {
		return nil, err
	}
	if operator.EnvironmentSizes != nil {
		return func() agents.EnvironmentSizes { return configured }, nil
	}
	return savedSizes(configured, platformsettings.NewFollower(platformsettings.Path, logger)), nil
}

func savedSizes(configured agents.EnvironmentSizes, saved *platformsettings.Follower) func() agents.EnvironmentSizes {
	size := func(s platformsettings.Size) agents.EnvironmentSize {
		return agents.EnvironmentSize{CPU: s.CPU, Memory: s.Memory, Disk: s.Disk}
	}
	return func() agents.EnvironmentSizes {
		sizes := saved.Values().EnvironmentSizes
		if sizes == nil {
			return configured
		}
		return agents.EnvironmentSizes{Default: size(sizes.Default), Max: size(sizes.Max)}
	}
}

// followSoftwarePolicy returns what the console decided about the software catalogue, as of the moment.
func followSoftwarePolicy(saved *platformsettings.Follower) func() agents.SoftwarePolicy {
	return func() agents.SoftwarePolicy {
		v := saved.Values()
		return agents.SoftwarePolicy{Disabled: v.DisabledSoftware, AcceptedTerms: v.AcceptedTerms}
	}
}
