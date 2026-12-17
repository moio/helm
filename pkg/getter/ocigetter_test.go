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

package getter

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/distribution/distribution/v3/configuration"
	distregistry "github.com/distribution/distribution/v3/registry"
	_ "github.com/distribution/distribution/v3/registry/storage/driver/inmemory" // in-memory storage for the test registry
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	chart "helm.sh/helm/v4/pkg/chart/v2"
	chartutil "helm.sh/helm/v4/pkg/chart/v2/util"
	"helm.sh/helm/v4/pkg/registry"
)

func TestOCIGetter(t *testing.T) {
	g, err := NewOCIGetter(WithURL("oci://example.com"))
	require.NoError(t, err)

	_, ok := g.(*OCIGetter)
	require.True(t, ok, "Expected NewOCIGetter to produce an *OCIGetter")

	cd := "../../testdata"
	join := filepath.Join
	ca, pub, priv := join(cd, "rootca.crt"), join(cd, "crt.pem"), join(cd, "key.pem")
	timeout := time.Second * 5
	transport := &http.Transport{}
	insecureSkipVerifyTLS := false
	plainHTTP := false

	// Test with getterOptions
	g, err = NewOCIGetter(
		WithBasicAuth("I", "Am"),
		WithTLSClientConfig(pub, priv, ca),
		WithTimeout(timeout),
		WithTransport(transport),
		WithInsecureSkipVerifyTLS(insecureSkipVerifyTLS),
		WithPlainHTTP(plainHTTP),
	)
	require.NoError(t, err)

	og, ok := g.(*OCIGetter)
	require.True(t, ok, "expected NewOCIGetter to produce an *OCIGetter")
	assert.Equal(t, "I", og.opts.username, "Expected NewOCIGetter to contain %q as the username, got %q", "I", og.opts.username)
	assert.Equal(t, "Am", og.opts.password, "Expected NewOCIGetter to contain %q as the password, got %q", "Am", og.opts.password)
	assert.Equal(t, pub, og.opts.certFile, "Expected NewOCIGetter to contain %q as the public key file, got %q", pub, og.opts.certFile)
	assert.Equal(t, priv, og.opts.keyFile, "Expected NewOCIGetter to contain %q as the private key file, got %q", priv, og.opts.keyFile)
	assert.Equal(t, ca, og.opts.caFile, "Expected NewOCIGetter to contain %q as the CA file, got %q", ca, og.opts.caFile)
	assert.Equal(t, timeout, og.opts.timeout, "Expected NewOCIGetter to contain %s as Timeout flag, got %s", timeout, og.opts.timeout)
	assert.Equal(t, transport, og.opts.transport, "Expected NewOCIGetter to contain %p as Transport, got %p", transport, og.opts.transport)
	assert.Equal(t, plainHTTP, og.opts.plainHTTP, "Expected NewOCIGetter to have plainHTTP as %t, got %t", plainHTTP, og.opts.plainHTTP)
	assert.Equal(t, insecureSkipVerifyTLS, og.opts.insecureSkipVerifyTLS, "Expected NewOCIGetter to have insecureSkipVerifyTLS as %t, got %t", insecureSkipVerifyTLS, og.opts.insecureSkipVerifyTLS)

	// Test if setting registryClient is being passed to the ops
	registryClient, err := registry.NewClient()
	require.NoError(t, err)

	g, err = NewOCIGetter(
		WithRegistryClient(registryClient),
	)
	require.NoError(t, err)
	og, ok = g.(*OCIGetter)
	require.True(t, ok, "expected NewOCIGetter to produce an *OCIGetter")
	assert.Equal(t, registryClient, og.opts.registryClient, "Expected NewOCIGetter to contain %p as RegistryClient, got %p", registryClient, og.opts.registryClient)
}

// TestOCIGetterClosesIdleConnectionsAfterPull checks that a pull performed by
// a self-built registry client leaves no open connection against the registry:
// net/http can pool a requestless connection after the concurrent blob fetches
// of a pull, and the registry's http.Server.Shutdown only closes such a
// connection once it is older than 5s, stalling teardown.
func TestOCIGetterClosesIdleConnectionsAfterPull(t *testing.T) {
	lnCfg := &net.ListenConfig{}
	ln, err := lnCfg.Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)

	// An in-memory distribution registry without auth, so the OCIGetter's
	// self-built client can pull anonymously.
	config := &configuration.Configuration{}
	config.HTTP.Addr = ln.Addr().String()
	config.Storage = map[string]configuration.Parameters{"inmemory": map[string]any{}}
	reg, err := distregistry.NewRegistry(t.Context(), config)
	require.NoError(t, err)
	// Release the reserved port so ListenAndServe can claim it.
	ln.Close()

	host := ln.Addr().String()
	go func() {
		_ = reg.ListenAndServe()
	}()
	require.Eventually(t, func() bool {
		conn, err := (&net.Dialer{Timeout: time.Second}).DialContext(t.Context(), "tcp", host)
		if err != nil {
			return false
		}
		conn.Close()
		return true
	}, 30*time.Second, 20*time.Millisecond, "test registry never started listening on %s", host)

	// Build a small chart in-memory and push it with a registry client the
	// test controls.
	chartDir := t.TempDir()
	ch := &chart.Chart{
		Metadata: &chart.Metadata{
			APIVersion: chart.APIVersionV2,
			Name:       "empty",
			Version:    "0.0.1",
		},
	}
	tgzPath, err := chartutil.Save(ch, chartDir)
	require.NoError(t, err)
	pusher, err := registry.NewClient(
		registry.ClientOptPlainHTTP(),
		registry.ClientOptCredentialsFile(filepath.Join(t.TempDir(), "config.json")))
	require.NoError(t, err)
	content, err := os.ReadFile(tgzPath)
	require.NoError(t, err)
	ref := host + "/u/ocitestuser/empty:0.0.1"
	_, err = pusher.Push(content, ref)
	require.NoError(t, err)
	// The pusher is the test's own client; drop its pooled connections so
	// only the OCIGetter's behaviour is measured below.
	pusher.CloseIdleConnections()

	// Pull it through an OCIGetter with no registry client provided, so the
	// getter builds its own client (the leaking shape).
	g, err := NewOCIGetter(WithPlainHTTP(true))
	require.NoError(t, err)
	buf, err := g.Get("oci://" + ref)
	require.NoError(t, err)
	require.NotEmpty(t, buf.Bytes())

	// The pull is done: the registry must be able to shut down gracefully
	// right away, with no pooled connection keeping it alive.
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	start := time.Now()
	err = reg.Shutdown(ctx)
	elapsed := time.Since(start)
	require.NoError(t, err, "registry Shutdown did not complete gracefully within 2s (took %s): the getter left a connection open", elapsed)
	assert.Less(t, elapsed, time.Second, "registry Shutdown should return immediately")
}

func TestOCIHTTPTransportReuse(t *testing.T) {
	g := OCIGetter{}

	_, err := g.newRegistryClient()

	require.NoError(t, err)

	require.NotNil(t, g.transport, "Expected non nil value for transport")

	transport1 := g.transport

	_, err = g.newRegistryClient()

	require.NoError(t, err)

	require.NotNil(t, g.transport, "Expected non nil value for transport")

	transport2 := g.transport

	require.Equal(t, transport2, transport1, "Expected default transport to be reused")
}
