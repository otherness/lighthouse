package inrepo

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"testing"

	"github.com/jenkins-x/lighthouse/pkg/config/job"

	"github.com/h2non/gock"

	"github.com/jenkins-x/lighthouse/pkg/config"
	"github.com/jenkins-x/lighthouse/pkg/filebrowser"
	fbfake "github.com/jenkins-x/lighthouse/pkg/filebrowser/fake"
	"github.com/jenkins-x/lighthouse/pkg/plugins"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMergeConfig(t *testing.T) {
	owner := "myorg"
	repo := "loadtest"
	ref := "master"

	fileBrowsers, err := filebrowser.NewFileBrowsers(filebrowser.GitHubURL, fbfake.NewFakeFileBrowser("test_data", true))
	require.NoError(t, err, "failed to create filebrowsers")

	cfg := &config.Config{}
	pluginCfg := &plugins.Configuration{}
	fc := filebrowser.NewFetchCache()
	flag, err := MergeTriggers(cfg, pluginCfg, fileBrowsers, fc, NewResolverCache(), owner, repo, ref)
	require.NoError(t, err, "failed to merge configs")
	assert.True(t, flag, "did not return merge flag")

	LogConfig(t, cfg)

	r := owner + "/" + repo
	assert.Len(t, cfg.Presubmits[r], 2, "presubmits for repo %s", r)
	assert.Len(t, cfg.Postsubmits[r], 1, "postsubmits for repo %s", r)

	presubmit := cfg.Presubmits[r][0]
	assert.False(t, presubmit.Optional, "Optional for presubmit %s", presubmit.Context)
	assert.False(t, presubmit.SkipReport, "SkipReport for presubmit %s", presubmit.Context)
	assert.True(t, presubmit.ContextRequired(), "ContextRequired() for presubmit %s", presubmit.Context)
}

func TestInvalidConfigs(t *testing.T) {
	invalidRepos := []string{"duplicate-presubmit", "duplicate-postsubmit"}
	for _, repo := range invalidRepos {
		owner := "myorg"
		ref := "master"

		fileBrowsers, err := filebrowser.NewFileBrowsers(filebrowser.GitHubURL, fbfake.NewFakeFileBrowser("test_data", true))
		require.NoError(t, err, "failed to create filebrowsers")

		fc := filebrowser.NewFetchCache()
		_, err = LoadTriggerConfig(fileBrowsers, fc, NewResolverCache(), owner, repo, ref)
		require.Errorf(t, err, "should have failed to load triggers from repo %s/%s with ref %s", owner, repo, ref)

		t.Logf("got expected error loading invalid configuration on repo %s of: %s", repo, err.Error())
	}
}

func TestEmptyDirectoryDoesNotFail(t *testing.T) {
	fileBrowsers, err := filebrowser.NewFileBrowsers(filebrowser.GitHubURL, fbfake.NewFakeFileBrowser(filepath.Join("test_data", "empty_dir"), false))
	require.NoError(t, err, "failed to create filebrowsers")
	fc := filebrowser.NewFetchCache()

	owner := "myorg"
	repo := "myrepo"
	ref := "master"
	config, err := LoadTriggerConfig(fileBrowsers, fc, NewResolverCache(), owner, repo, ref)
	require.NoErrorf(t, err, "should not fail to load triggers for repo %s/%s with ref %s", owner, repo, ref)
	require.NotNil(t, config, "no config for repo %s/%s with ref %s", owner, repo, ref)

	assert.Empty(t, config.Spec.Presubmits, "should have no presubmits")
	assert.Empty(t, config.Spec.Postsubmits, "should have no postsubmits")
}

func TestLoadJobFromURL(t *testing.T) {
	defer gock.Off()

	gock.New("https://raw.githubusercontent.com").
		Get("/rawlingsj/test/master/foo.yaml").
		Reply(200).
		Type("application/json").
		File("test_data/load_url/foo.yaml")

	j := &job.Base{}
	fc := filebrowser.NewFetchCache()
	err := loadJobBaseFromSourcePath(nil, nil, fc, NewResolverCache(), j, "", "", "https://raw.githubusercontent.com/rawlingsj/test/master/foo.yaml", "")
	assert.NoError(t, err, "should not have an error returned")
	assert.Equal(t, "jenkinsxio/chuck:0.0.1", j.PipelineRunSpec.PipelineSpec.Tasks[0].TaskSpec.Steps[0].Image, "image name for task is not correct")
}

func TestBasicAuthGit(t *testing.T) {
	expectedToken := base64.StdEncoding.EncodeToString([]byte("bot:secret-token"))

	tests := []struct {
		name      string
		gitServer string
		gitUser   string
		gitToken  string
		targetURL string
		want      string
	}{
		{
			name:      "matches full https GIT_SERVER URL",
			gitServer: "https://ghe.example.com",
			gitUser:   "bot",
			gitToken:  "secret-token",
			targetURL: "https://ghe.example.com/org/repo/raw/main/pipeline.yaml",
			want:      expectedToken,
		},
		{
			name:      "matches GIT_SERVER URL with trailing slash and path",
			gitServer: "https://ghe.example.com/",
			gitUser:   "bot",
			gitToken:  "secret-token",
			targetURL: "https://ghe.example.com/org/repo/raw/main/pipeline.yaml",
			want:      expectedToken,
		},
		{
			name:      "matches hostname case-insensitively",
			gitServer: "https://GHE.Example.COM",
			gitUser:   "bot",
			gitToken:  "secret-token",
			targetURL: "https://ghe.example.com/org/repo/raw/main/pipeline.yaml",
			want:      expectedToken,
		},
		{
			name:      "matches explicit default https port",
			gitServer: "https://ghe.example.com",
			gitUser:   "bot",
			gitToken:  "secret-token",
			targetURL: "https://ghe.example.com:443/org/repo/raw/main/pipeline.yaml",
			want:      expectedToken,
		},
		{
			name:      "matches custom port",
			gitServer: "https://ghe.example.com:8443",
			gitUser:   "bot",
			gitToken:  "secret-token",
			targetURL: "https://ghe.example.com:8443/org/repo/raw/main/pipeline.yaml",
			want:      expectedToken,
		},
		{
			name:      "matches legacy bare hostname GIT_SERVER",
			gitServer: "ghe.example.com",
			gitUser:   "bot",
			gitToken:  "secret-token",
			targetURL: "https://ghe.example.com/org/repo/raw/main/pipeline.yaml",
			want:      expectedToken,
		},
		{
			name:      "matches http GIT_SERVER",
			gitServer: "http://gitea.local:3000",
			gitUser:   "bot",
			gitToken:  "secret-token",
			targetURL: "http://gitea.local:3000/org/repo/raw/main/pipeline.yaml",
			want:      expectedToken,
		},
		{
			name:      "rejects different host",
			gitServer: "https://ghe.example.com",
			gitUser:   "bot",
			gitToken:  "secret-token",
			targetURL: "https://other.example.com/org/repo/raw/main/pipeline.yaml",
			want:      "",
		},
		{
			name:      "rejects https to http scheme downgrade",
			gitServer: "https://ghe.example.com",
			gitUser:   "bot",
			gitToken:  "secret-token",
			targetURL: "http://ghe.example.com/org/repo/raw/main/pipeline.yaml",
			want:      "",
		},
		{
			name:      "rejects mismatched port",
			gitServer: "https://ghe.example.com",
			gitUser:   "bot",
			gitToken:  "secret-token",
			targetURL: "https://ghe.example.com:9000/org/repo/raw/main/pipeline.yaml",
			want:      "",
		},
		{
			name:      "rejects unset GIT_SERVER",
			gitServer: "",
			gitUser:   "bot",
			gitToken:  "secret-token",
			targetURL: "https://ghe.example.com/org/repo/raw/main/pipeline.yaml",
			want:      "",
		},
		{
			name:      "rejects empty host when GIT_SERVER is unset",
			gitServer: "",
			gitUser:   "bot",
			gitToken:  "secret-token",
			targetURL: "/relative/path.yaml",
			want:      "",
		},
		{
			name:      "returns empty when credentials are missing",
			gitServer: "https://ghe.example.com",
			gitUser:   "bot",
			gitToken:  "",
			targetURL: "https://ghe.example.com/org/repo/raw/main/pipeline.yaml",
			want:      "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("GIT_SERVER", tc.gitServer)
			t.Setenv("GIT_USER", tc.gitUser)
			t.Setenv("GIT_TOKEN", tc.gitToken)

			parsed, err := url.Parse(tc.targetURL)
			require.NoError(t, err)
			assert.Equal(t, tc.want, basicAuthGit(parsed))
		})
	}
}

func TestGetPipelineFromURLAuthAndRedirects(t *testing.T) {
	expectedAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("bot:secret-token"))

	var otherHostAuth []string
	otherServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		otherHostAuth = r.Header.Values("Authorization")
		_, _ = w.Write([]byte("from-other-host"))
	}))
	defer otherServer.Close()

	var sameHostAuth []string
	gitServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/direct":
			sameHostAuth = r.Header.Values("Authorization")
			_, _ = w.Write([]byte("direct-ok"))
		case "/redirect-same":
			http.Redirect(w, r, "/direct", http.StatusFound)
		case "/redirect-other":
			http.Redirect(w, r, otherServer.URL+"/file", http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	}))
	defer gitServer.Close()

	t.Setenv("GIT_SERVER", gitServer.URL)
	t.Setenv("GIT_USER", "bot")
	t.Setenv("GIT_TOKEN", "secret-token")

	t.Run("attaches basic auth for matching GIT_SERVER URL", func(t *testing.T) {
		sameHostAuth = nil
		data, err := getPipelineFromURL(gitServer.URL + "/direct")
		require.NoError(t, err)
		assert.Equal(t, "direct-ok", string(data))
		assert.Equal(t, []string{expectedAuth}, sameHostAuth)
	})

	t.Run("preserves single basic auth header on same-server redirect", func(t *testing.T) {
		sameHostAuth = nil
		data, err := getPipelineFromURL(gitServer.URL + "/redirect-same")
		require.NoError(t, err)
		assert.Equal(t, "direct-ok", string(data))
		assert.Equal(t, []string{expectedAuth}, sameHostAuth)
	})

	t.Run("strips basic auth on cross-server redirect", func(t *testing.T) {
		otherHostAuth = nil
		data, err := getPipelineFromURL(gitServer.URL + "/redirect-other")
		require.NoError(t, err)
		assert.Equal(t, "from-other-host", string(data))
		assert.Empty(t, otherHostAuth)
	})
}
