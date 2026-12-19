// Copyright 2024 The Carvel Authors.
// SPDX-License-Identifier: Apache-2.0

package image_test

import (
	"archive/tar"
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"carvel.dev/imgpkg/pkg/imgpkg/image"
	"carvel.dev/imgpkg/pkg/imgpkg/internal/util"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/empty"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/tarball"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDirImageMultiLayerOverlay(t *testing.T) {
	layerFromFiles := func(files map[string]string) []byte {
		var layerContents bytes.Buffer
		tarWriter := tar.NewWriter(&layerContents)
		for name, body := range files {
			require.NoError(t, tarWriter.WriteHeader(&tar.Header{
				Name:     name,
				Mode:     0600,
				Size:     int64(len(body)),
				Typeflag: tar.TypeReg,
			}))
			_, err := tarWriter.Write([]byte(body))
			require.NoError(t, err)
		}
		require.NoError(t, tarWriter.Close())
		return layerContents.Bytes()
	}
	layerFromBytes := func(contents []byte) v1.Layer {
		layer, err := tarball.LayerFromOpener(func() (io.ReadCloser, error) {
			return io.NopCloser(bytes.NewReader(contents)), nil
		})
		require.NoError(t, err)
		return layer
	}

	baseLayer := layerFromBytes(layerFromFiles(map[string]string{
		"config.yaml": "replicas: 1\n",
		"legacy.yaml": "enabled: true\n",
	}))
	topLayer := layerFromBytes(layerFromFiles(map[string]string{
		"config.yaml":     "replicas: 3\n",
		".wh.legacy.yaml": "",
	}))
	img, err := mutate.AppendLayers(empty.Image, baseLayer, topLayer)
	require.NoError(t, err)

	outputDir := t.TempDir()
	require.NoError(t, image.NewDirImage(outputDir, img, util.NewNoopLogger()).AsDirectory())

	contents, err := os.ReadFile(filepath.Join(outputDir, "config.yaml"))
	require.NoError(t, err)
	assert.Equal(t, "replicas: 3\n", string(contents))
	assert.NoFileExists(t, filepath.Join(outputDir, "legacy.yaml"))
}

func TestDirImageMultiLayerDirectoryWhiteouts(t *testing.T) {
	layerFromFiles := func(files map[string]string) []byte {
		var layerContents bytes.Buffer
		tarWriter := tar.NewWriter(&layerContents)
		for name, body := range files {
			require.NoError(t, tarWriter.WriteHeader(&tar.Header{
				Name:     name,
				Mode:     0600,
				Size:     int64(len(body)),
				Typeflag: tar.TypeReg,
			}))
			_, err := tarWriter.Write([]byte(body))
			require.NoError(t, err)
		}
		require.NoError(t, tarWriter.Close())
		return layerContents.Bytes()
	}
	layerFromBytes := func(contents []byte) v1.Layer {
		layer, err := tarball.LayerFromOpener(func() (io.ReadCloser, error) {
			return io.NopCloser(bytes.NewReader(contents)), nil
		})
		require.NoError(t, err)
		return layer
	}

	t.Run("whiteout suppresses lower file in nested directory", func(t *testing.T) {
		baseLayer := layerFromBytes(layerFromFiles(map[string]string{
			"config/legacy.yaml": "enabled: true\n",
			"config/keep.yaml":   "enabled: true\n",
		}))
		topLayer := layerFromBytes(layerFromFiles(map[string]string{
			"config/.wh.legacy.yaml": "",
		}))
		img, err := mutate.AppendLayers(empty.Image, baseLayer, topLayer)
		require.NoError(t, err)

		outputDir := t.TempDir()
		require.NoError(t, image.NewDirImage(outputDir, img, util.NewNoopLogger()).AsDirectory())
		assert.NoFileExists(t, filepath.Join(outputDir, "config", "legacy.yaml"))
		assert.FileExists(t, filepath.Join(outputDir, "config", "keep.yaml"))
	})

	t.Run("opaque whiteout suppresses lower directory contents", func(t *testing.T) {
		baseLayer := layerFromBytes(layerFromFiles(map[string]string{
			"config/lower.yaml": "enabled: true\n",
		}))
		topLayer := layerFromBytes(layerFromFiles(map[string]string{
			"config/.wh..wh..opq": "",
			"config/upper.yaml":   "enabled: true\n",
		}))
		img, err := mutate.AppendLayers(empty.Image, baseLayer, topLayer)
		require.NoError(t, err)

		outputDir := t.TempDir()
		require.NoError(t, image.NewDirImage(outputDir, img, util.NewNoopLogger()).AsDirectory())
		assert.NoFileExists(t, filepath.Join(outputDir, "config", "lower.yaml"))
		assert.FileExists(t, filepath.Join(outputDir, "config", "upper.yaml"))
	})
}

func TestDirImage(t *testing.T) {
	tests := struct {
		info map[string][]struct {
			path string
			key  string
		}
	}{
		info: map[string][]struct {
			path string
			key  string
		}{
			"macos": {
				{
					key:  "new",
					path: "test_assets/img_tar.macos.new.tar",
				},
				{
					key:  "old",
					path: "test_assets/img_tar.macos.old.tar",
				},
			},
			"windows": {
				{
					key:  "new",
					path: "test_assets/img_tar.windows.new.tar",
				},
				{
					key:  "old",
					path: "test_assets/img_tar.windows.old.tar",
				},
			},
		},
	}
	for osName, test := range tests.info {
		for _, tInfo := range test {
			t.Run(fmt.Sprintf("open image tar created in %s from %s imgpkg version", osName, tInfo.key), func(t *testing.T) {
				img, err := image.NewFileImage(tInfo.path, nil)
				require.NoError(t, err)
				folder, err := os.MkdirTemp("", "test")
				require.NoError(t, err)

				imgDir := image.NewDirImage(folder, img, util.NewNoopLevelLogger())
				require.NoError(t, imgDir.AsDirectory())

				// TODO: maybe check if the files are present
			})
		}
	}

	t.Run("When extracting tar that contains files and folders with permissions", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("permissions values are different in windows because of umask")
		}
		img, err := image.NewFileImage(filepath.Join("test_assets", "img_tar_with_permissions.tar"), nil)
		require.NoError(t, err)
		folder := t.TempDir()

		imgDir := image.NewDirImage(folder, img, util.NewNoopLogger())
		require.NoError(t, imgDir.AsDirectory())

		// this is true using umask 022 that will remove the write bit from the permissions
		expectedPermissions := map[string]string{
			"folder_all":                      "drwxr-xr-x",
			"folder_all/exec_perm_all.sh":     "-rwxr-xr-x",
			"folder_all/some_file.txt":        "-rw-r--r--",
			"folder_group":                    "drwxr-xr-x",
			"folder_group/exec_perm_group.sh": "-rwxr-xr-x",
			"folder_group/some_other.txt":     "-rw-r--r--",
		}
		filepath.WalkDir(folder, func(path string, _ fs.DirEntry, _ error) error {
			if path == folder {
				return nil
			}
			key := strings.ReplaceAll(path, folder+string(filepath.Separator), "")
			key = strings.ReplaceAll(key, "/", string(filepath.Separator))
			fInfo, err := os.Stat(path)
			require.NoError(t, err)
			assert.Equal(t, expectedPermissions[key], fInfo.Mode().String(), fmt.Sprintf("validating file %s", key))
			return nil
		})
	})
}
