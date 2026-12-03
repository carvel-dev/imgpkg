// Copyright 2026 The Carvel Authors.
// SPDX-License-Identifier: Apache-2.0

package signature

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"carvel.dev/imgpkg/pkg/imgpkg/imageset"
	regname "github.com/google/go-containerregistry/pkg/name"
	regv1 "github.com/google/go-containerregistry/pkg/v1"
	regremote "github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/google/go-containerregistry/pkg/v1/remote/transport"
)

// Artifact types used by cosign and sigstore clients for OCI 1.1 referrers.
// The sigstore bundle type is "application/vnd.dev.sigstore.bundle[.vX.Y]+json" (sigstore-go, pkg/bundle),
// and cosign's own artifacts are "application/vnd.dev.cosign.artifact.<sig|att|sbom>.v1+json" (cosign, pkg/oci/remote).
const (
	sigstoreBundleTypePrefix = "application/vnd.dev.sigstore.bundle"
	cosignArtifactTypePrefix = "application/vnd.dev.cosign.artifact."
	emptyConfigMediaType     = "application/vnd.oci.empty.v1+json"
)

// ReferrersReader Interface that knows how to list the manifests that refer to a digest
type ReferrersReader interface {
	Referrers(digest regname.Digest) (*regv1.IndexManifest, error)
	Get(reference regname.Reference) (*regremote.Descriptor, error)
}

// ReferrersFinder Finds the OCI 1.1 artifacts attached to an image
type ReferrersFinder interface {
	Referrers(reference regname.Digest) ([]imageset.UnprocessedImageRef, error)
}

// Referrers finds the cosign and sigstore OCI 1.1 referrers of an image, which is where cosign v3 stores
// signatures and attestations. Other kinds of referrers are ignored.
type Referrers struct {
	registry ReferrersReader
}

// NewReferrers constructor for Referrers
func NewReferrers(reg ReferrersReader) *Referrers {
	return &Referrers{registry: reg}
}

// Referrers returns the cosign and sigstore manifests that have the provided image as their subject,
// and, recursively, the ones that have those manifests as their subject
func (r Referrers) Referrers(imageRef regname.Digest) ([]imageset.UnprocessedImageRef, error) {
	var refs []imageset.UnprocessedImageRef
	visited := map[string]struct{}{imageRef.DigestStr(): {}}
	pending := []regname.Digest{imageRef}

	for len(pending) > 0 {
		subject := pending[0]
		pending = pending[1:]

		index, err := r.registry.Referrers(subject)
		if err != nil {
			if transportErr, ok := err.(*transport.Error); ok && transportErr.StatusCode == http.StatusForbidden {
				fallbackTag := subject.Context().Tag(strings.Replace(subject.DigestStr(), ":", "-", 1))
				return nil, AccessDeniedErr{imageRef: fallbackTag.String()}
			}
			return nil, fmt.Errorf("listing referrers of '%s': %s", subject.Name(), err)
		}

		for _, desc := range index.Manifests {
			if _, seen := visited[desc.Digest.String()]; seen {
				continue
			}
			visited[desc.Digest.String()] = struct{}{}

			referrer := subject.Context().Digest(desc.Digest.String())
			isCosign, err := r.isCosignArtifact(referrer, desc)
			if err != nil {
				return nil, err
			}
			if !isCosign {
				continue
			}
			refs = append(refs, imageset.UnprocessedImageRef{DigestRef: referrer.Name()})
			pending = append(pending, referrer)
		}
	}
	return refs, nil
}

// isCosignArtifact reads the manifest when the listing has no artifact type or the empty config type,
// because go-containerregistry before v0.22.0 lists the config media type in fallback tag indexes.
func (r Referrers) isCosignArtifact(referrer regname.Digest, desc regv1.Descriptor) (bool, error) {
	if desc.ArtifactType != "" && desc.ArtifactType != emptyConfigMediaType {
		return isCosignArtifactType(desc.ArtifactType), nil
	}
	got, err := r.registry.Get(referrer)
	if err != nil {
		if transportErr, ok := err.(*transport.Error); ok && transportErr.StatusCode == http.StatusNotFound {
			return false, nil
		}
		return false, fmt.Errorf("reading referrer '%s': %s", referrer.Name(), err)
	}
	var manifest struct {
		ArtifactType string `json:"artifactType"`
		Config       struct {
			MediaType string `json:"mediaType"`
		} `json:"config"`
	}
	if err := json.Unmarshal(got.Manifest, &manifest); err != nil {
		return false, fmt.Errorf("parsing manifest of referrer '%s': %s", referrer.Name(), err)
	}
	artifactType := manifest.ArtifactType
	if artifactType == "" {
		artifactType = manifest.Config.MediaType
	}
	return isCosignArtifactType(artifactType), nil
}

func isCosignArtifactType(artifactType string) bool {
	return strings.HasPrefix(artifactType, sigstoreBundleTypePrefix) || strings.HasPrefix(artifactType, cosignArtifactTypePrefix)
}
