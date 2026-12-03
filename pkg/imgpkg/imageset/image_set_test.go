// Copyright 2026 The Carvel Authors.
// SPDX-License-Identifier: Apache-2.0

package imageset_test

import (
	"fmt"
	"sync"
	"testing"

	"carvel.dev/imgpkg/pkg/imgpkg/image"
	"carvel.dev/imgpkg/pkg/imgpkg/imagedesc"
	"carvel.dev/imgpkg/pkg/imgpkg/imageset"
	"carvel.dev/imgpkg/pkg/imgpkg/registry/registryfakes"
	regname "github.com/google/go-containerregistry/pkg/name"
	regv1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/random"
	regremote "github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/google/go-containerregistry/pkg/v1/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type noopLogger struct{}

func (noopLogger) Logf(string, ...interface{})   {}
func (noopLogger) Tracef(string, ...interface{}) {}
func (noopLogger) Debugf(string, ...interface{}) {}

type imageWithRef struct {
	regv1.Image
	ref string
}

func (i imageWithRef) Ref() string { return i.ref }
func (i imageWithRef) Tag() string { return "" }

type recordingRegistry struct {
	*registryfakes.FakeImagesReaderWriter
	lock    sync.Mutex
	written map[string]regv1.Hash
	batches [][]regv1.Hash
}

func newRecordingRegistry(t *testing.T) *recordingRegistry {
	reg := &recordingRegistry{FakeImagesReaderWriter: &registryfakes.FakeImagesReaderWriter{}, written: map[string]regv1.Hash{}}
	reg.MultiWriteStub = func(toWrite map[regname.Reference]regremote.Taggable, _ int, _ chan regv1.Update) error {
		reg.lock.Lock()
		defer reg.lock.Unlock()
		var batch []regv1.Hash
		for ref, taggable := range toWrite {
			digest, err := taggable.(regv1.Image).Digest()
			require.NoError(t, err)
			reg.written[ref.String()] = digest
			batch = append(batch, digest)
		}
		reg.batches = append(reg.batches, batch)
		return nil
	}
	reg.DigestStub = func(ref regname.Reference) (regv1.Hash, error) {
		reg.lock.Lock()
		defer reg.lock.Unlock()
		digest, ok := reg.written[ref.String()]
		if !ok {
			return regv1.Hash{}, fmt.Errorf("%s was not written", ref)
		}
		return digest, nil
	}
	return reg
}

func randomImage(t *testing.T) regv1.Image {
	img, err := random.Image(10, 1)
	require.NoError(t, err)
	return img
}

func referrerOf(t *testing.T, subject regv1.Image) regv1.Image {
	digest, err := subject.Digest()
	require.NoError(t, err)
	referrer, ok := mutate.Subject(randomImage(t), regv1.Descriptor{Digest: digest, MediaType: types.OCIManifestSchema1, Size: 1}).(regv1.Image)
	require.True(t, ok)
	return referrer
}

func toImport(t *testing.T, imgs ...regv1.Image) []imagedesc.ImageOrIndex {
	var items []imagedesc.ImageOrIndex
	for _, img := range imgs {
		digest, err := img.Digest()
		require.NoError(t, err)
		var withRef imagedesc.ImageWithRef = imageWithRef{img, "source.io/repo@" + digest.String()}
		items = append(items, imagedesc.ImageOrIndex{Image: &withRef})
	}
	return items
}

func digestOf(t *testing.T, img regv1.Image) regv1.Hash {
	digest, err := img.Digest()
	require.NoError(t, err)
	return digest
}

func TestImageSet_Import(t *testing.T) {
	dest, err := regname.NewRepository("dest.io/repo")
	require.NoError(t, err)
	imageSet := imageset.NewImageSet(2, noopLogger{}, image.DefaultTagGenerator{})

	t.Run("it writes manifests with a subject after the others, one per subject in each round", func(t *testing.T) {
		subject1 := randomImage(t)
		subject2 := randomImage(t)
		referrer1a := referrerOf(t, subject1)
		referrer1b := referrerOf(t, subject1)
		referrer2 := referrerOf(t, subject2)
		reg := newRecordingRegistry(t)

		imported, err := imageSet.Import(toImport(t, referrer1a, subject1, referrer1b, subject2, referrer2), dest, reg)
		require.NoError(t, err)

		assert.Len(t, imported.All(), 5)
		require.Len(t, reg.batches, 3)
		assert.ElementsMatch(t, []regv1.Hash{digestOf(t, subject1), digestOf(t, subject2)}, reg.batches[0])
		assert.Contains(t, reg.batches[1], digestOf(t, referrer2))
		assert.Len(t, reg.batches[1], 2)
		assert.Len(t, reg.batches[2], 1)
		assert.ElementsMatch(t, []regv1.Hash{digestOf(t, referrer1a), digestOf(t, referrer1b), digestOf(t, referrer2)}, append(reg.batches[1], reg.batches[2]...))
	})

	t.Run("it writes a manifest with a subject when it is the only item", func(t *testing.T) {
		referrer := referrerOf(t, randomImage(t))
		reg := newRecordingRegistry(t)

		imported, err := imageSet.Import(toImport(t, referrer), dest, reg)
		require.NoError(t, err)

		assert.Len(t, imported.All(), 1)
		assert.Equal(t, [][]regv1.Hash{{digestOf(t, referrer)}}, reg.batches)
	})
}
