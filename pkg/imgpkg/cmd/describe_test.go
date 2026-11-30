// Copyright 2024 The Carvel Authors.
// SPDX-License-Identifier: Apache-2.0

package cmd

import (
	"bytes"
	"strings"
	"testing"

	"carvel.dev/imgpkg/pkg/imgpkg/internal/util"
	"github.com/stretchr/testify/require"
)

func TestPrintAnnotationsAlignsMultilineValues(t *testing.T) {
	buf := bytes.NewBufferString("")
	logger := util.NewIndentedLogger(util.NewBufferLogger(buf))
	printer := bundleTextPrinter{}

	key := "kbld.carvel.dev/origins"
	printer.printAnnotations(map[string]string{
		"kbld.carvel.dev/id": "index.docker.io/dkalinin/k8s-simple-app:latest",
		key:                  "- resolved:\n    tag: latest\n    url: index.docker.io/dkalinin/k8s-simple-app:latest\n",
	}, logger)

	continuationIndent := strings.Repeat(" ", len(key)+2)
	expected := "  Annotations:\n" +
		"    kbld.carvel.dev/id: index.docker.io/dkalinin/k8s-simple-app:latest\n" +
		"    kbld.carvel.dev/origins: - resolved:\n" +
		"    " + continuationIndent + "    tag: latest\n" +
		"    " + continuationIndent + "    url: index.docker.io/dkalinin/k8s-simple-app:latest\n"
	require.Equal(t, expected, buf.String())
}
