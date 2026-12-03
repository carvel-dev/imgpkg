// Copyright 2024 The Carvel Authors.
// SPDX-License-Identifier: Apache-2.0

package cmd

import "github.com/spf13/cobra"

type SignatureFlags struct {
	CopyCosignSignatures bool
}

func (s *SignatureFlags) Set(cmd *cobra.Command) {
	cmd.Flags().BoolVar(&s.CopyCosignSignatures, "cosign-signatures", false, "Find and copy cosign signatures for images: cosign and sigstore OCI 1.1 referrers, or the signature tag for images without them")
}
