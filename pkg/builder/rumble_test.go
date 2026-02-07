package builder

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/daleiii/podsync-web/pkg/feed"
	"github.com/daleiii/podsync-web/pkg/model"
)

func TestParseRumbleURL_Channel(t *testing.T) {
	link, _ := url.ParseRequestURI("https://rumble.com/c/ChannelName")
	kind, id, err := parseRumbleURL(link)
	require.NoError(t, err)
	require.Equal(t, model.TypeChannel, kind)
	require.Equal(t, "ChannelName", id)
}

func TestParseRumbleURL_ChannelWithTrailingPath(t *testing.T) {
	link, _ := url.ParseRequestURI("https://rumble.com/c/ChannelName/videos")
	kind, id, err := parseRumbleURL(link)
	require.NoError(t, err)
	require.Equal(t, model.TypeChannel, kind)
	require.Equal(t, "ChannelName", id)
}

func TestParseRumbleURL_User(t *testing.T) {
	link, _ := url.ParseRequestURI("https://rumble.com/user/Username")
	kind, id, err := parseRumbleURL(link)
	require.NoError(t, err)
	require.Equal(t, model.TypeUser, kind)
	require.Equal(t, "Username", id)
}

func TestParseRumbleURL_UserWithTrailingPath(t *testing.T) {
	link, _ := url.ParseRequestURI("https://rumble.com/user/Username/videos")
	kind, id, err := parseRumbleURL(link)
	require.NoError(t, err)
	require.Equal(t, model.TypeUser, kind)
	require.Equal(t, "Username", id)
}

func TestParseRumbleURL_Invalid(t *testing.T) {
	// Bare domain
	link, _ := url.ParseRequestURI("https://rumble.com/")
	_, _, err := parseRumbleURL(link)
	require.Error(t, err)

	// Video URL (not supported as feed)
	link, _ = url.ParseRequestURI("https://rumble.com/v1abc-some-title.html")
	_, _, err = parseRumbleURL(link)
	require.Error(t, err)

	// Missing ID
	link, _ = url.ParseRequestURI("https://rumble.com/c/")
	_, _, err = parseRumbleURL(link)
	require.Error(t, err)
}

func TestParseURL_Rumble(t *testing.T) {
	info, err := ParseURL("https://rumble.com/c/TestChannel")
	require.NoError(t, err)
	require.Equal(t, model.ProviderRumble, info.Provider)
	require.Equal(t, model.TypeChannel, info.LinkType)
	require.Equal(t, "TestChannel", info.ItemID)

	info, err = ParseURL("https://rumble.com/user/TestUser")
	require.NoError(t, err)
	require.Equal(t, model.ProviderRumble, info.Provider)
	require.Equal(t, model.TypeUser, info.LinkType)
	require.Equal(t, "TestUser", info.ItemID)
}

func TestParseURL_RumbleWithoutScheme(t *testing.T) {
	info, err := ParseURL("rumble.com/c/TestChannel")
	require.NoError(t, err)
	require.Equal(t, model.ProviderRumble, info.Provider)
	require.Equal(t, model.TypeChannel, info.LinkType)
	require.Equal(t, "TestChannel", info.ItemID)
}

func TestParseRumbleDuration(t *testing.T) {
	tests := []struct {
		input    string
		expected time.Duration
		hasError bool
	}{
		{"12:34", 12*time.Minute + 34*time.Second, false},
		{"1:23:45", 1*time.Hour + 23*time.Minute + 45*time.Second, false},
		{"0:30", 30 * time.Second, false},
		{"", 0, true},
		{"abc", 0, true},
		{"1:2:3:4", 0, true},
	}

	for _, tt := range tests {
		d, err := parseRumbleDuration(tt.input)
		if tt.hasError {
			assert.Error(t, err, "input: %s", tt.input)
		} else {
			assert.NoError(t, err, "input: %s", tt.input)
			assert.Equal(t, tt.expected, d, "input: %s", tt.input)
		}
	}
}

const testRumbleHTML = `<!DOCTYPE html>
<html>
<body>
<div class="channel-header--content">
  <div class="channel-header--title"><h1>Test Channel</h1></div>
</div>
<div class="channel-header--thumb">
  <img src="https://rumble.com/thumb/channel.jpg" />
</div>
<section class="channel-listing__container">
  <div class="videostream thumbnail__grid--item">
    <a class="videostream__link" href="/v1abc-first-video.html">
      <img class="thumbnail__image" src="https://rumble.com/thumb/1.jpg" />
    </a>
    <h3 class="thumbnail__title">First Video</h3>
    <div class="videostream__description">First description</div>
    <div class="videostream__info">
      <span class="videostream__status--duration">12:34</span>
    </div>
    <div class="videostream__data">
      <time datetime="2024-01-15T10:00:00-05:00">Jan 15, 2024</time>
    </div>
  </div>
  <div class="videostream thumbnail__grid--item">
    <a class="videostream__link" href="/v2def-second-video.html">
      <img class="thumbnail__image" src="https://rumble.com/thumb/2.jpg" />
    </a>
    <h3 class="thumbnail__title">Second Video</h3>
    <div class="videostream__description">Second description</div>
    <div class="videostream__info">
      <span class="videostream__status--duration">1:05:00</span>
    </div>
    <div class="videostream__data">
      <time datetime="2024-01-10T08:00:00-05:00">Jan 10, 2024</time>
    </div>
  </div>
  <div class="videostream thumbnail__grid--item">
    <a class="videostream__link" href="/v3ghi-live-stream.html">
      <img class="thumbnail__image" src="https://rumble.com/thumb/3.jpg" />
    </a>
    <h3 class="thumbnail__title">Live Stream</h3>
    <div class="videostream__description">Live now!</div>
    <div class="videostream__info">
      <span class="videostream__status--live">LIVE</span>
    </div>
    <div class="videostream__data">
      <time datetime="2024-01-16T12:00:00-05:00">Jan 16, 2024</time>
    </div>
  </div>
</section>
</body>
</html>`

func newTestRumbleServer() *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, testRumbleHTML)
	}))
}

func TestRumbleBuilder_Build(t *testing.T) {
	server := newTestRumbleServer()
	defer server.Close()

	builder := &RumbleBuilder{
		client:  server.Client(),
		baseURL: server.URL,
	}

	cfg := &feed.Config{
		URL:      "https://rumble.com/c/TestChannel",
		Format:   model.FormatVideo,
		Quality:  model.QualityHigh,
		PageSize: 50,
	}

	result, err := builder.Build(context.Background(), cfg)
	require.NoError(t, err)

	assert.Equal(t, "Test Channel", result.Title)
	assert.Equal(t, "Test Channel", result.Author)
	assert.Equal(t, "https://rumble.com/thumb/channel.jpg", result.CoverArt)
	assert.Equal(t, model.ProviderRumble, result.Provider)
	assert.Equal(t, model.TypeChannel, result.LinkType)

	// Live stream should be skipped
	require.Len(t, result.Episodes, 2)

	// First episode
	ep := result.Episodes[0]
	assert.Equal(t, "1abc", ep.ID)
	assert.Equal(t, "First Video", ep.Title)
	assert.Equal(t, "First description", ep.Description)
	assert.Equal(t, int64(754), ep.Duration) // 12*60 + 34
	assert.Equal(t, "https://rumble.com/thumb/1.jpg", ep.Thumbnail)
	assert.Equal(t, "https://rumble.com/v1abc-first-video.html", ep.VideoURL)
	assert.Equal(t, model.EpisodeNew, ep.Status)

	// Second episode
	ep2 := result.Episodes[1]
	assert.Equal(t, "2def", ep2.ID)
	assert.Equal(t, "Second Video", ep2.Title)
	assert.Equal(t, int64(3900), ep2.Duration) // 1*3600 + 5*60
}

func TestRumbleBuilder_UserURL(t *testing.T) {
	server := newTestRumbleServer()
	defer server.Close()

	builder := &RumbleBuilder{
		client:  server.Client(),
		baseURL: server.URL,
	}

	cfg := &feed.Config{
		URL:      "https://rumble.com/user/TestUser",
		Format:   model.FormatVideo,
		Quality:  model.QualityHigh,
		PageSize: 50,
	}

	result, err := builder.Build(context.Background(), cfg)
	require.NoError(t, err)
	assert.Equal(t, model.TypeUser, result.LinkType)
	assert.Equal(t, "TestUser", result.ItemID)
	require.Len(t, result.Episodes, 2)
}

func TestRumbleBuilder_PageSizeLimit(t *testing.T) {
	server := newTestRumbleServer()
	defer server.Close()

	builder := &RumbleBuilder{
		client:  server.Client(),
		baseURL: server.URL,
	}

	cfg := &feed.Config{
		URL:      "https://rumble.com/c/TestChannel",
		Format:   model.FormatVideo,
		Quality:  model.QualityHigh,
		PageSize: 1,
	}

	result, err := builder.Build(context.Background(), cfg)
	require.NoError(t, err)
	require.Len(t, result.Episodes, 1)
	assert.Equal(t, "First Video", result.Episodes[0].Title)
}

func TestRumbleBuilder_HTTPError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	builder := &RumbleBuilder{
		client:  server.Client(),
		baseURL: server.URL,
	}

	cfg := &feed.Config{
		URL:      "https://rumble.com/c/TestChannel",
		Format:   model.FormatVideo,
		Quality:  model.QualityHigh,
		PageSize: 50,
	}

	_, err := builder.Build(context.Background(), cfg)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "404")
}
