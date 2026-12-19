// Copyright 2024 The Carvel Authors.
// SPDX-License-Identifier: Apache-2.0

package helpers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	ctlimg "carvel.dev/imgpkg/pkg/imgpkg/image"
	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/empty"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/partial"
	"github.com/google/go-containerregistry/pkg/v1/random"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/google/go-containerregistry/pkg/v1/types"
	"github.com/stretchr/testify/require"
)

type ImageFactory struct {
	Assets               *Assets
	T                    *testing.T
	signatureKeyLocation string
	logger               *Logger
}

func (i *ImageFactory) ImageDigest(imgRef string) string {
	imageRef, err := name.ParseReference(imgRef, name.WeakValidation)
	require.NoError(i.T, err)
	img, err := remote.Image(imageRef, remote.WithAuthFromKeychain(authn.DefaultKeychain))
	require.NoError(i.T, err)

	digest, err := img.Digest()
	require.NoError(i.T, err)
	return digest.String()
}

// GetImageLayersDigest will return image's layers digest
func (i *ImageFactory) GetImageLayersDigest(image string) []string {
	parsedImgRef, err := name.ParseReference(image, name.WeakValidation)
	require.NoError(i.T, err)

	v1Img, err := remote.Image(parsedImgRef, remote.WithAuthFromKeychain(authn.DefaultKeychain))
	require.NoError(i.T, err)

	imgLayers, err := v1Img.Layers()
	require.NoError(i.T, err)
	digestSha := []string{}
	for _, imgLayer := range imgLayers {
		digHash, err := imgLayer.Digest()
		require.NoError(i.T, err)
		digestSha = append(digestSha, digHash.String())
	}
	return digestSha
}

// GetImageLayersSizes will return image's layers sizes
func (i *ImageFactory) GetImageLayersSizes(image string) []int64 {
	parsedImgRef, err := name.ParseReference(image, name.WeakValidation)
	require.NoError(i.T, err)

	v1Img, err := remote.Image(parsedImgRef, remote.WithAuthFromKeychain(authn.DefaultKeychain))
	require.NoError(i.T, err)

	imgLayers, err := v1Img.Layers()
	require.NoError(i.T, err)
	sizes := []int64{}
	for _, imgLayer := range imgLayers {
		size, err := imgLayer.Size()
		require.NoError(i.T, err)
		sizes = append(sizes, size)
	}
	return sizes
}

// GetImageSize will return the total size of an image
func (i *ImageFactory) GetImageSize(image string) int64 {
	parsedImgRef, err := name.ParseReference(image, name.WeakValidation)
	require.NoError(i.T, err)

	v1Img, err := remote.Image(parsedImgRef, remote.WithAuthFromKeychain(authn.DefaultKeychain))
	require.NoError(i.T, err)

	imgLayers, err := v1Img.Layers()
	require.NoError(i.T, err)
	totalSize := int64(0)
	for _, imgLayer := range imgLayers {
		size, err := imgLayer.Size()
		require.NoError(i.T, err)
		totalSize += size
	}
	return totalSize
}

func (i *ImageFactory) PushImageWithANonDistributableLayer(imgRef string, mediaType types.MediaType) string {
	imageRef, err := name.ParseReference(imgRef, name.WeakValidation)
	require.NoError(i.T, err)

	layer, err := random.Layer(1024, mediaType)
	require.NoError(i.T, err)
	digest, err := layer.Digest()
	require.NoError(i.T, err)
	image, err := mutate.Append(empty.Image, mutate.Addendum{
		Layer: layer,
		URLs:  []string{fmt.Sprintf("%s://%s/v2/%s/blobs/%s", imageRef.Context().Registry.Scheme(), imageRef.Context().RegistryStr(), imageRef.Context().RepositoryStr(), digest)},
	})
	require.NoError(i.T, err)

	err = remote.WriteLayer(imageRef.Context(), layer, remote.WithAuthFromKeychain(authn.DefaultKeychain), remote.WithNondistributable)
	require.NoError(i.T, err)
	err = remote.Write(imageRef, image, remote.WithAuthFromKeychain(authn.DefaultKeychain))
	require.NoError(i.T, err)

	return digest.String()
}

func (i *ImageFactory) PushSimpleAppImageWithRandomFile(imgpkg Imgpkg, imgRef string) string {
	i.T.Helper()
	imgDir := i.Assets.CreateAndCopySimpleApp("simple-image")
	// Add file to ensure we have a different digest
	i.Assets.AddFileToFolder(filepath.Join(imgDir, "random-file.txt"), randString(500))

	out := imgpkg.Run([]string{"push", "--tty", "-i", imgRef, "-f", imgDir})
	return fmt.Sprintf("@%s", ExtractDigest(i.T, out))
}

func (i *ImageFactory) PushSimpleAppImageWithRandomFileWithAuth(imgpkg Imgpkg, imgRef string, host, username, password string) string {
	i.T.Helper()
	imgDir := i.Assets.CreateAndCopySimpleApp("simple-image")
	// Add file to ensure we have a different digest
	i.Assets.AddFileToFolder(filepath.Join(imgDir, "random-file.txt"), randString(500))

	out, err := imgpkg.RunWithOpts([]string{"push", "--tty", "-i", imgRef, "-f", imgDir}, RunOpts{
		EnvVars: []string{"IMGPKG_REGISTRY_HOSTNAME=" + host, "IMGPKG_REGISTRY_USERNAME=" + username, "IMGPKG_REGISTRY_PASSWORD=" + password},
	})
	require.NoError(i.T, err)
	return fmt.Sprintf("@%s", ExtractDigest(i.T, out))
}

func (i *ImageFactory) PushImageWithLayerSize(imgRef string, size int64) string {
	imageRef, err := name.ParseReference(imgRef, name.WeakValidation)
	require.NoError(i.T, err)

	layer, err := random.Layer(size, types.OCIUncompressedLayer)
	require.NoError(i.T, err)
	digest, err := layer.Digest()
	require.NoError(i.T, err)
	image, err := mutate.Append(empty.Image, mutate.Addendum{
		Layer: layer,
		URLs:  []string{fmt.Sprintf("%s://%s/v2/%s/blobs/%s", imageRef.Context().Registry.Scheme(), imageRef.Context().RegistryStr(), imageRef.Context().RepositoryStr(), digest)},
	})
	require.NoError(i.T, err)

	err = remote.WriteLayer(imageRef.Context(), layer, remote.WithAuthFromKeychain(authn.DefaultKeychain))
	require.NoError(i.T, err)
	err = remote.Write(imageRef, image, remote.WithAuthFromKeychain(authn.DefaultKeychain))
	require.NoError(i.T, err)

	return digest.String()
}

func (i *ImageFactory) PushImageIndex(imgRef string) {
	imageRef, err := name.ParseReference(imgRef, name.WeakValidation)
	require.NoError(i.T, err)

	index, err := random.Index(1024, 1, 2)
	require.NoError(i.T, err)

	err = remote.WriteIndex(imageRef, index, remote.WithAuthFromKeychain(authn.DefaultKeychain))
	require.NoError(i.T, err)
}

func (i *ImageFactory) SignImage(imgRef string) string {
	cmdArgs := []string{"sign", "-key", filepath.Join(i.signatureKeyLocation, "cosign.key"), imgRef}
	i.logger.Debugf("Running 'cosign %s'\n", strings.Join(cmdArgs, " "))

	cmd := exec.Command("cosign", cmdArgs...)

	cmd.Env = os.Environ()
	cmd.Env = append(cmd.Env, "COSIGN_PASSWORD=")

	var stderr, stdout bytes.Buffer
	cmd.Stderr = &stderr
	cmd.Stdout = &stdout

	err := cmd.Run()
	require.NoError(i.T, err, fmt.Sprintf("error: %s", stderr.String()))

	stderrStr := stderr.String()
	match := regexp.MustCompile(":(sha256-[0123456789abcdef]{64}.*)").FindStringSubmatch(stderrStr)
	require.Len(i.T, match, 2)
	return match[1]
}

func (i *ImageFactory) Download(imgRef, location string) {
	imageReg, err := name.ParseReference(imgRef, name.WeakValidation)
	require.NoError(i.T, err)
	img, err := remote.Image(imageReg, remote.WithAuthFromKeychain(authn.DefaultKeychain))
	require.NoError(i.T, err)

	output := bytes.NewBufferString("")
	logger := Logger{Buf: output}
	err = ctlimg.NewDirImage(filepath.Join(location), img, logger).AsDirectory()
	require.NoError(i.T, err)
}

// AttachReferrer pushes an OCI 1.1 artifact manifest shaped like a cosign v3 bundle, with artifactType set and an
// empty config, whose subject is imgRef, and returns its digest
func (i *ImageFactory) AttachReferrer(imgRef string, artifactType string) string {
	i.T.Helper()

	auth := remote.WithAuthFromKeychain(authn.DefaultKeychain)
	ref, err := name.ParseReference(imgRef, name.WeakValidation)
	require.NoError(i.T, err)
	subject, err := remote.Head(ref, auth)
	require.NoError(i.T, err)

	config, err := partial.CompressedToLayer(blob{content: []byte("{}"), mediaType: "application/vnd.oci.empty.v1+json"})
	require.NoError(i.T, err)
	layer, err := random.Layer(64, types.MediaType(artifactType))
	require.NoError(i.T, err)
	var descs []v1.Descriptor
	for _, l := range []v1.Layer{config, layer} {
		require.NoError(i.T, remote.WriteLayer(ref.Context(), l, auth))
		digest, err := l.Digest()
		require.NoError(i.T, err)
		size, err := l.Size()
		require.NoError(i.T, err)
		mediaType, err := l.MediaType()
		require.NoError(i.T, err)
		descs = append(descs, v1.Descriptor{MediaType: mediaType, Digest: digest, Size: size})
	}

	raw, err := json.Marshal(struct {
		v1.Manifest
		ArtifactType string `json:"artifactType"`
	}{
		Manifest: v1.Manifest{
			SchemaVersion: 2,
			MediaType:     types.OCIManifestSchema1,
			Config:        descs[0],
			Layers:        descs[1:],
			Subject:       subject,
		},
		ArtifactType: artifactType,
	})
	require.NoError(i.T, err)
	digest, _, err := v1.SHA256(bytes.NewReader(raw))
	require.NoError(i.T, err)
	err = remote.Put(ref.Context().Digest(digest.String()), rawManifest{raw: raw, mediaType: types.OCIManifestSchema1}, auth)
	require.NoError(i.T, err)
	return digest.String()
}

type rawManifest struct {
	raw       []byte
	mediaType types.MediaType
}

func (r rawManifest) RawManifest() ([]byte, error)        { return r.raw, nil }
func (r rawManifest) MediaType() (types.MediaType, error) { return r.mediaType, nil }

type blob struct {
	content   []byte
	mediaType types.MediaType
}

func (b blob) Digest() (v1.Hash, error) {
	digest, _, err := v1.SHA256(bytes.NewReader(b.content))
	return digest, err
}
func (b blob) Compressed() (io.ReadCloser, error) {
	return io.NopCloser(bytes.NewReader(b.content)), nil
}
func (b blob) Size() (int64, error)                { return int64(len(b.content)), nil }
func (b blob) MediaType() (types.MediaType, error) { return b.mediaType, nil }
