// Copyright 2026 The Carvel Authors.
// SPDX-License-Identifier: Apache-2.0

package v1_test

import (
	"testing"

	v1 "carvel.dev/imgpkg/pkg/imgpkg/v1"
	"github.com/stretchr/testify/require"
)

func TestCopyToRepositoryRejectsDestinationTag(t *testing.T) {
	origin, opts, reg := testSetup(nil, "", "", "", "")
	_, err := v1.CopyToRepository(origin, "registry.io/repo:tag", opts, reg)
	require.EqualError(t, err, "cannot specify a tag in the destination repository")
}

func TestCopyToRepositoryRejectsMalformedDestination(t *testing.T) {
	origin, opts, reg := testSetup(nil, "", "", "", "")
	_, err := v1.CopyToRepository(origin, "localhost:5000", opts, reg)
	require.EqualError(t, err, "destination repository is not valid. "+
		"The format allowed is registry.io/some-image or registry.io:11111/some-image")
}
