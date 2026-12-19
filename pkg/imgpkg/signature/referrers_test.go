// Copyright 2026 The Carvel Authors.
// SPDX-License-Identifier: Apache-2.0

package signature_test

import (
	"errors"
	"net/http"
	"testing"

	"carvel.dev/imgpkg/pkg/imgpkg/imageset"
	"carvel.dev/imgpkg/pkg/imgpkg/lockconfig"
	"carvel.dev/imgpkg/pkg/imgpkg/signature"
	"carvel.dev/imgpkg/pkg/imgpkg/signature/signaturefakes"
	regname "github.com/google/go-containerregistry/pkg/name"
	regv1 "github.com/google/go-containerregistry/pkg/v1"
	regremote "github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/google/go-containerregistry/pkg/v1/remote/transport"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	subjectDigest   = "sha256:4c8b96d4fffdfae29258d94a22ae4ad1fe36139d47288b8960d9958d1e63a9d0"
	referrer1Digest = "sha256:cf31af331f38d1d7158470e095b132acd126a7180a54f263d386da88eb681d93"
	referrer2Digest = "sha256:be154cc2b1211a9f98f4d708f4266650c9129784d0485d4507d9b0fa05d928b6"
	referrer3Digest = "sha256:56cb33b3b4bc45509c5ff7513ddc6ed78764f9ad5165cc32826e04da49d5462b"
)

type fakeReferrersReader struct {
	// referrers maps a subject digest to the descriptors listed for it
	referrers map[string][]regv1.Descriptor
	// manifests maps a digest to the raw manifest returned by Get
	manifests map[string]string
	err       error
	getErr    error
	listed    []string
	got       []string
}

func (f *fakeReferrersReader) Referrers(digest regname.Digest) (*regv1.IndexManifest, error) {
	f.listed = append(f.listed, digest.DigestStr())
	return &regv1.IndexManifest{Manifests: f.referrers[digest.DigestStr()]}, f.err
}

func (f *fakeReferrersReader) Get(ref regname.Reference) (*regremote.Descriptor, error) {
	f.got = append(f.got, ref.Identifier())
	if f.getErr != nil {
		return nil, f.getErr
	}
	raw, ok := f.manifests[ref.Identifier()]
	if !ok {
		return nil, &transport.Error{StatusCode: http.StatusNotFound}
	}
	return &regremote.Descriptor{Manifest: []byte(raw)}, nil
}

func desc(t *testing.T, digest, artifactType string) regv1.Descriptor {
	h, err := regv1.NewHash(digest)
	require.NoError(t, err)
	return regv1.Descriptor{Digest: h, ArtifactType: artifactType}
}

func TestReferrers_Referrers(t *testing.T) {
	subject, err := regname.NewDigest("registry.io/repo/img@" + subjectDigest)
	require.NoError(t, err)

	t.Run("it returns cosign and sigstore referrers in the repository of the subject", func(t *testing.T) {
		reader := &fakeReferrersReader{referrers: map[string][]regv1.Descriptor{subjectDigest: {
			desc(t, referrer1Digest, "application/vnd.dev.sigstore.bundle.v0.3+json"),
			desc(t, referrer2Digest, "application/vnd.dev.cosign.artifact.sbom.v1+json"),
		}}}

		refs, err := signature.NewReferrers(reader).Referrers(subject)
		require.NoError(t, err)

		assert.Equal(t, []imageset.UnprocessedImageRef{
			{DigestRef: "registry.io/repo/img@" + referrer1Digest},
			{DigestRef: "registry.io/repo/img@" + referrer2Digest},
		}, refs)
	})

	t.Run("it skips referrers that are not from cosign or sigstore without reading them", func(t *testing.T) {
		reader := &fakeReferrersReader{referrers: map[string][]regv1.Descriptor{subjectDigest: {
			desc(t, referrer1Digest, "application/vnd.cncf.notary.signature"),
			desc(t, referrer2Digest, "application/spdx+json"),
		}}}

		refs, err := signature.NewReferrers(reader).Referrers(subject)
		require.NoError(t, err)
		assert.Empty(t, refs)
		assert.Empty(t, reader.got)
	})

	t.Run("it skips a referrer whose manifest is gone", func(t *testing.T) {
		reader := &fakeReferrersReader{referrers: map[string][]regv1.Descriptor{subjectDigest: {desc(t, referrer1Digest, "")}}}

		refs, err := signature.NewReferrers(reader).Referrers(subject)
		require.NoError(t, err)
		assert.Empty(t, refs)
	})

	t.Run("it wraps an error reading a referrer", func(t *testing.T) {
		reader := &fakeReferrersReader{
			referrers: map[string][]regv1.Descriptor{subjectDigest: {desc(t, referrer1Digest, "")}},
			getErr:    errors.New("boom"),
		}

		_, err := signature.NewReferrers(reader).Referrers(subject)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "boom")
		assert.Contains(t, err.Error(), "registry.io/repo/img@"+referrer1Digest)
	})

	t.Run("it reads the manifest when the listing has the empty config media type as the artifact type", func(t *testing.T) {
		reader := &fakeReferrersReader{
			referrers: map[string][]regv1.Descriptor{subjectDigest: {desc(t, referrer1Digest, "application/vnd.oci.empty.v1+json")}},
			manifests: map[string]string{
				referrer1Digest: `{"artifactType":"application/vnd.dev.sigstore.bundle.v0.3+json","config":{"mediaType":"application/vnd.oci.empty.v1+json"}}`,
			},
		}

		refs, err := signature.NewReferrers(reader).Referrers(subject)
		require.NoError(t, err)

		assert.Equal(t, []imageset.UnprocessedImageRef{{DigestRef: "registry.io/repo/img@" + referrer1Digest}}, refs)
	})

	t.Run("it reads the manifest when the listing has no artifact type", func(t *testing.T) {
		reader := &fakeReferrersReader{
			referrers: map[string][]regv1.Descriptor{subjectDigest: {desc(t, referrer1Digest, ""), desc(t, referrer2Digest, ""), desc(t, referrer3Digest, "")}},
			manifests: map[string]string{
				referrer1Digest: `{"artifactType":"application/vnd.dev.sigstore.bundle.v0.3+json","config":{"mediaType":"application/vnd.oci.empty.v1+json"}}`,
				referrer2Digest: `{"config":{"mediaType":"application/vnd.dev.cosign.artifact.sig.v1+json"}}`,
				referrer3Digest: `{"config":{"mediaType":"application/vnd.oci.empty.v1+json"}}`,
			},
		}

		refs, err := signature.NewReferrers(reader).Referrers(subject)
		require.NoError(t, err)

		assert.Equal(t, []imageset.UnprocessedImageRef{
			{DigestRef: "registry.io/repo/img@" + referrer1Digest},
			{DigestRef: "registry.io/repo/img@" + referrer2Digest},
		}, refs)
	})

	t.Run("it returns the referrers of the referrers", func(t *testing.T) {
		reader := &fakeReferrersReader{
			referrers: map[string][]regv1.Descriptor{
				subjectDigest:   {desc(t, referrer1Digest, "application/vnd.dev.sigstore.bundle.v0.3+json")},
				referrer1Digest: {desc(t, referrer2Digest, "application/vnd.dev.sigstore.bundle.v0.3+json"), desc(t, referrer3Digest, "application/spdx+json")},
			},
		}

		refs, err := signature.NewReferrers(reader).Referrers(subject)
		require.NoError(t, err)

		assert.Equal(t, []imageset.UnprocessedImageRef{
			{DigestRef: "registry.io/repo/img@" + referrer1Digest},
			{DigestRef: "registry.io/repo/img@" + referrer2Digest},
		}, refs)
		assert.Equal(t, []string{subjectDigest, referrer1Digest, referrer2Digest}, reader.listed)
	})

	t.Run("it stops when referrers form a cycle", func(t *testing.T) {
		reader := &fakeReferrersReader{referrers: map[string][]regv1.Descriptor{
			subjectDigest:   {desc(t, referrer1Digest, "application/vnd.dev.sigstore.bundle.v0.3+json")},
			referrer1Digest: {desc(t, referrer2Digest, "application/vnd.dev.sigstore.bundle.v0.3+json")},
			referrer2Digest: {desc(t, referrer1Digest, "application/vnd.dev.sigstore.bundle.v0.3+json"), desc(t, subjectDigest, "application/vnd.dev.sigstore.bundle.v0.3+json")},
		}}

		refs, err := signature.NewReferrers(reader).Referrers(subject)
		require.NoError(t, err)

		assert.Len(t, refs, 2)
	})

	t.Run("it returns no referrers when the subject has none", func(t *testing.T) {
		refs, err := signature.NewReferrers(&fakeReferrersReader{}).Referrers(subject)
		require.NoError(t, err)
		assert.Empty(t, refs)
	})

	t.Run("it returns AccessDeniedErr when the registry answers forbidden", func(t *testing.T) {
		_, err := signature.NewReferrers(&fakeReferrersReader{err: &transport.Error{StatusCode: http.StatusForbidden}}).Referrers(subject)
		var deniedErr signature.AccessDeniedErr
		require.ErrorAs(t, err, &deniedErr)
		assert.Equal(t, "registry.io/repo/img:sha256-"+subjectDigest[len("sha256:"):], deniedErr.ImageRef())
	})

	t.Run("it wraps any other error", func(t *testing.T) {
		_, err := signature.NewReferrers(&fakeReferrersReader{err: errors.New("boom")}).Referrers(subject)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "boom")
		assert.Contains(t, err.Error(), "registry.io/repo/img@"+subjectDigest)
	})
}

func TestSignatureRetriever_Referrers(t *testing.T) {
	newFinder := func() *signaturefakes.FakeFinder {
		finder := &signaturefakes.FakeFinder{}
		finder.SignatureReturns(imageset.UnprocessedImageRef{}, signature.NotFoundErr{})
		return finder
	}
	images := []lockconfig.ImageRef{{Image: "registry.io/repo/img@" + subjectDigest}}

	withSignatureTag := func() *signaturefakes.FakeFinder {
		finder := &signaturefakes.FakeFinder{}
		finder.SignatureReturns(imageset.UnprocessedImageRef{DigestRef: "registry.io/repo/img@" + referrer1Digest, Tag: "sha256-abc.sig"}, nil)
		return finder
	}
	signatureTag := lockconfig.ImageRef{Image: "registry.io/repo/img@" + referrer1Digest, Annotations: map[string]string{"tag": "sha256-abc.sig"}}

	t.Run("it returns the referrers and skips the cosign signature tag", func(t *testing.T) {
		finder := withSignatureTag()
		referrers := &fakeReferrersFinder{refs: []imageset.UnprocessedImageRef{{DigestRef: "registry.io/repo/img@" + referrer2Digest}}}

		found, err := signature.NewSignaturesWithReferrers(finder, referrers, 2).FetchForImageRefs(images)
		require.NoError(t, err)

		assert.Equal(t, []lockconfig.ImageRef{{Image: "registry.io/repo/img@" + referrer2Digest, Annotations: map[string]string{"tag": ""}}}, found)
		assert.Zero(t, finder.SignatureCallCount())
	})

	t.Run("it returns the cosign signature tag when the image has no referrers", func(t *testing.T) {
		found, err := signature.NewSignaturesWithReferrers(withSignatureTag(), &fakeReferrersFinder{}, 2).FetchForImageRefs(images)
		require.NoError(t, err)

		assert.Equal(t, []lockconfig.ImageRef{signatureTag}, found)
	})

	t.Run("it returns the cosign signature tag when the referrers are denied", func(t *testing.T) {
		found, err := signature.NewSignaturesWithReferrers(withSignatureTag(), &fakeReferrersFinder{err: signature.AccessDeniedErr{}}, 2).FetchForImageRefs(images)

		var fetchErr *signature.FetchError
		require.ErrorAs(t, err, &fetchErr)
		assert.Len(t, fetchErr.AllErrors, 1)
		assert.Equal(t, []lockconfig.ImageRef{signatureTag}, found)
	})

	t.Run("it returns the referrers when there is no cosign signature tag", func(t *testing.T) {
		referrers := &fakeReferrersFinder{refs: []imageset.UnprocessedImageRef{{DigestRef: "registry.io/repo/img@" + referrer2Digest}}}

		unprocessed := imageset.NewUnprocessedImageRefs()
		unprocessed.Add(imageset.UnprocessedImageRef{DigestRef: images[0].Image})
		found, err := signature.NewSignaturesWithReferrers(newFinder(), referrers, 2).Fetch(unprocessed)
		require.NoError(t, err)

		assert.Equal(t, []imageset.UnprocessedImageRef{{DigestRef: "registry.io/repo/img@" + referrer2Digest}}, found.All())
	})

	t.Run("denied referrers behave like denied signatures when calling Fetch", func(t *testing.T) {
		referrers := &fakeReferrersFinder{err: signature.AccessDeniedErr{}}

		unprocessed := imageset.NewUnprocessedImageRefs()
		unprocessed.Add(imageset.UnprocessedImageRef{DigestRef: images[0].Image})
		found, err := signature.NewSignaturesWithReferrers(newFinder(), referrers, 2).Fetch(unprocessed)
		require.NoError(t, err)
		assert.Empty(t, found.All())
	})

	t.Run("it fails when referrers cannot be listed", func(t *testing.T) {
		referrers := &fakeReferrersFinder{err: errors.New("boom")}

		_, err := signature.NewSignaturesWithReferrers(newFinder(), referrers, 2).FetchForImageRefs(images)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "boom")
	})
}

type fakeReferrersFinder struct {
	refs []imageset.UnprocessedImageRef
	err  error
}

func (f fakeReferrersFinder) Referrers(regname.Digest) ([]imageset.UnprocessedImageRef, error) {
	return f.refs, f.err
}
