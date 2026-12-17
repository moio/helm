/*
Copyright The Helm Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"helm.sh/helm/v4/pkg/cli"
	"helm.sh/helm/v4/pkg/helmpath"
	"helm.sh/helm/v4/pkg/helmpath/xdg"
)

// TestMain isolates the package's tests from the caller's Helm home, so that a
// command that does not explicitly pass --repository-config (or the other
// location flags) cannot read the developer's real repositories.yaml or write
// to their real cache.
func TestMain(m *testing.M) {
	home, err := os.MkdirTemp("", "helm-cmd-test-")
	if err != nil {
		panic(err)
	}
	for _, key := range []string{
		helmpath.CacheHomeEnvVar,
		helmpath.ConfigHomeEnvVar,
		helmpath.DataHomeEnvVar,
		"HELM_REPOSITORY_CONFIG",
		"HELM_REPOSITORY_CACHE",
		"HELM_CONTENT_CACHE",
		"HELM_REGISTRY_CONFIG",
		"HELM_PLUGINS",
	} {
		os.Unsetenv(key)
	}
	os.Setenv(xdg.CacheHomeEnvVar, filepath.Join(home, "cache"))
	os.Setenv(xdg.ConfigHomeEnvVar, filepath.Join(home, "config"))
	os.Setenv(xdg.DataHomeEnvVar, filepath.Join(home, "data"))
	settings = cli.New()

	code := m.Run()
	os.RemoveAll(home)
	os.Exit(code)
}
