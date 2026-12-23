package plugin

import (
	"fmt"
	"os"
	"testing"

	"codeberg.org/6543/go-yaml2json"
	"github.com/stretchr/testify/assert"
	"github.com/urfave/cli/v2"
)

var defaultTestSettings = Settings{
	Daemon: Daemon{
		StoragePath: "/var/lib/docker",
	},
	Build: Build{
		Context:         ".",
		Tags:            *cli.NewStringSlice("latest"),
		TagsDefaultName: "latest",
		LabelsAuto:      true,
		Pull:            true,
	},
	DefaultLogin: Login{
		Registry: "https://index.docker.io/v1/",
	},
	LoginsRaw:       "[]",
	Cleanup:         true,
	CustomCertStore: "/etc/docker/certs.d/",
}

func TestDefaultLogin(t *testing.T) {
	s := defaultTestSettings
	assert.NoError(t, newSettingsOnly(&s).Validate())
	if assert.Len(t, s.Logins, 1) {
		assert.EqualValues(t, defaultTestSettings.DefaultLogin.Registry, s.Logins[0].Registry)
	}

	// only use login to auth to registrys
	loginsRaw, err := yaml2json.Convert([]byte(`
- registry: https://index.docker.io/v1/
  username: docker_username
  password: docker_password
- registry: https://codeberg.org
  username: cb_username
  password: cb_password`))
	assert.NoError(t, err)
	s.LoginsRaw = string(loginsRaw)
	assert.NoError(t, newSettingsOnly(&s).Validate())
	if assert.Len(t, s.Logins, 2) {
		assert.EqualValues(t, defaultTestSettings.DefaultLogin.Registry, s.Logins[0].Registry)
	}

	// mixed login settings ('logins' and 'username', 'password' are used)
	s = defaultTestSettings
	loginsRaw, err = yaml2json.Convert([]byte(`
- registry: https://codeberg.org
  username: cb_username
  password: cb_password`))
	assert.NoError(t, err)
	s.LoginsRaw = string(loginsRaw)
	s.DefaultLogin.Username = "docker_username"
	s.DefaultLogin.Password = "docker_password"
	assert.NoError(t, newSettingsOnly(&s).Validate())
	if assert.Len(t, s.Logins, 2) {
		assert.EqualValues(t, defaultTestSettings.DefaultLogin.Registry, s.Logins[0].Registry)
	}

	// ignore default registry
	s = defaultTestSettings
	loginsRaw, err = yaml2json.Convert([]byte(`
- registry: https://codeberg.org
  username: cb_username
  password: cb_password`))
	assert.NoError(t, err)
	s.LoginsRaw = string(loginsRaw)
	assert.NoError(t, newSettingsOnly(&s).Validate())
	if assert.Len(t, s.Logins, 1) {
		assert.EqualValues(t, "https://codeberg.org", s.Logins[0].Registry)
	}
}

func TestAutoCache(t *testing.T) {
	// Auto-cache derives cache image from first repo entry.
	s := defaultTestSettings
	s.Build.Repo = *cli.NewStringSlice("gowerstreet/myapp")
	s.Build.AutoCache = true
	assert.NoError(t, newSettingsOnly(&s).Validate())
	assert.EqualValues(t, []string{"gowerstreet/myapp:buildcache"}, s.Build.CacheImages.Value())

	// Explicit cache_images suppresses auto-cache.
	s = defaultTestSettings
	s.Build.Repo = *cli.NewStringSlice("gowerstreet/myapp")
	s.Build.AutoCache = true
	s.Build.CacheImages = *cli.NewStringSlice("gowerstreet/myapp:custom-cache")
	assert.NoError(t, newSettingsOnly(&s).Validate())
	assert.EqualValues(t, []string{"gowerstreet/myapp:custom-cache"}, s.Build.CacheImages.Value())

	// Dry-run suppresses auto-cache (no push, so no cache write).
	s = defaultTestSettings
	s.Build.Repo = *cli.NewStringSlice("gowerstreet/myapp")
	s.Build.AutoCache = true
	s.Dryrun = true
	assert.NoError(t, newSettingsOnly(&s).Validate())
	assert.Empty(t, s.Build.CacheImages.Value())

	// auto_cache=false disables the behaviour.
	s = defaultTestSettings
	s.Build.Repo = *cli.NewStringSlice("gowerstreet/myapp")
	s.Build.AutoCache = false
	assert.NoError(t, newSettingsOnly(&s).Validate())
	assert.Empty(t, s.Build.CacheImages.Value())
}

// defaultGCConfig is the worker GC section always appended to auto-generated buildkit configs.
const defaultGCConfig = "\n[worker]\n[worker.oci]\ngc = true\ngckeepstorage = 1000\n\n[[worker.oci.gcpolicy]]\nkeepBytes = 536870912\nkeepDuration = 7200\n"

func TestWriteBuildkitConfig(t *testing.T) {
	settings := defaultTestSettings
	assert.NoError(t, newSettingsOnly(&settings).Validate())
	assert.EqualValues(t, defaultGCConfig[1:], settings.Daemon.BuildkitConfig) // no leading newline when GC is the only section

	settings = defaultTestSettings
	settings.Daemon.BuildkitDebug = true
	assert.NoError(t, newSettingsOnly(&settings).Validate())
	assert.EqualValues(t, "debug = true\n"+defaultGCConfig, settings.Daemon.BuildkitConfig)

	settings = defaultTestSettings
	settings.Daemon.Mirror = "mirror.example.com"
	assert.NoError(t, newSettingsOnly(&settings).Validate())
	assert.EqualValues(t, "[registry]\n[registry.'docker.io']\nmirrors = ['mirror.example.com']\n"+defaultGCConfig, settings.Daemon.BuildkitConfig)

	settings = defaultTestSettings
	settings.DefaultLogin.Registry = "codeberg.org"
	tmpDir, err := os.MkdirTemp("", "go-test-*")
	assert.NoError(t, err)
	settings.CustomCertStore = tmpDir
	defer os.RemoveAll(tmpDir)
	assert.NoError(t, os.Mkdir(tmpDir+"/codeberg.org", os.ModePerm))
	caFile, err := os.Create(tmpDir + "/codeberg.org/" + "ca.crt")
	assert.NoError(t, err)
	assert.NoError(t, caFile.Close())

	assert.NoError(t, newSettingsOnly(&settings).Validate())
	assert.EqualValues(t, fmt.Sprintf("[registry]\n[registry.'codeberg.org']\nca = ['%s/codeberg.org/ca.crt']\n"+defaultGCConfig, tmpDir), settings.Daemon.BuildkitConfig)
}

func TestWritesAutoCache(t *testing.T) {
	assert.True(t, writesAutoCache("", "", ""))
	assert.True(t, writesAutoCache("push", "main", "main"))
	assert.True(t, writesAutoCache("manual", "main", "main"))
	assert.False(t, writesAutoCache("push", "feature", "main"))
	assert.False(t, writesAutoCache("pull_request", "main", "main"))
	assert.False(t, writesAutoCache("pull_request_metadata", "main", "main"))
}

func TestSkipped(t *testing.T) {
	file := t.TempDir() + "/.unchanged"
	assert.False(t, Settings{}.Skipped())
	assert.False(t, Settings{SkipFile: file}.Skipped())
	assert.NoError(t, os.WriteFile(file, nil, 0o600))
	assert.True(t, Settings{SkipFile: file}.Skipped())
}
