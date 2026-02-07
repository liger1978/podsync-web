package builder

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/pkg/errors"

	"github.com/daleiii/podsync-web/pkg/feed"
	"github.com/daleiii/podsync-web/pkg/model"
)

var rumbleVideoIDRegexp = regexp.MustCompile(`/v([a-z0-9]+)-`)

type RumbleBuilder struct {
	client  *http.Client
	baseURL string // empty means use rumble.com, set for testing
}

func (b *RumbleBuilder) Build(_ context.Context, cfg *feed.Config) (*model.Feed, error) {
	info, err := ParseURL(cfg.URL)
	if err != nil {
		return nil, errors.Wrap(err, "failed to parse URL")
	}

	base := "https://rumble.com"
	if b.baseURL != "" {
		base = b.baseURL
	}

	var pageURL string
	switch info.LinkType {
	case model.TypeChannel:
		pageURL = fmt.Sprintf("%s/c/%s", base, info.ItemID)
	case model.TypeUser:
		pageURL = fmt.Sprintf("%s/user/%s", base, info.ItemID)
	default:
		return nil, errors.Errorf("unsupported rumble feed type: %s", info.LinkType)
	}

	resp, err := b.client.Get(pageURL)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to fetch rumble page: %s", pageURL)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, errors.Errorf("rumble returned status %d for %s", resp.StatusCode, pageURL)
	}

	return parseRumblePage(resp.Body, info, cfg, pageURL)
}

func parseRumblePage(body io.Reader, info model.Info, cfg *feed.Config, pageURL string) (*model.Feed, error) {
	doc, err := goquery.NewDocumentFromReader(body)
	if err != nil {
		return nil, errors.Wrap(err, "failed to parse rumble HTML")
	}

	result := &model.Feed{
		ItemID:    info.ItemID,
		Provider:  info.Provider,
		LinkType:  info.LinkType,
		Format:    cfg.Format,
		Quality:   cfg.Quality,
		PageSize:  cfg.PageSize,
		ItemURL:   pageURL,
		UpdatedAt: time.Now().UTC(),
	}

	// Extract channel metadata
	header := doc.Find("div.channel-header--content")
	result.Title = strings.TrimSpace(header.Find("div.channel-header--title h1").Text())
	if result.Title == "" {
		result.Title = info.ItemID
	}
	result.Author = result.Title

	thumbImg := doc.Find("div.channel-header--thumb img")
	if src, ok := thumbImg.Attr("src"); ok {
		result.CoverArt = src
	}

	// Extract episodes
	added := 0
	doc.Find("section.channel-listing__container div.videostream.thumbnail__grid--item").Each(func(_ int, s *goquery.Selection) {
		if added >= result.PageSize {
			return
		}

		// Skip live streams
		if s.Find(".videostream__status--live").Length() > 0 {
			return
		}

		ep := &model.Episode{
			Status: model.EpisodeNew,
		}

		ep.Title = strings.TrimSpace(s.Find("h3.thumbnail__title").Text())
		ep.Description = strings.TrimSpace(s.Find("div.videostream__description").Text())

		// Duration
		durationText := strings.TrimSpace(s.Find(".videostream__status--duration").Text())
		if durationText != "" {
			if d, parseErr := parseRumbleDuration(durationText); parseErr == nil {
				ep.Duration = int64(d.Seconds())
				ep.Size = ep.Duration * 200000 // rough estimate for video bitrate
			}
		}

		// Publish date
		timeEl := s.Find("div.videostream__data time")
		if dt, ok := timeEl.Attr("datetime"); ok {
			if t, parseErr := time.Parse(time.RFC3339, dt); parseErr == nil {
				ep.PubDate = t
			} else if t, parseErr := time.Parse("2006-01-02T15:04:05-07:00", dt); parseErr == nil {
				ep.PubDate = t
			}
		}

		// Video link and ID
		linkEl := s.Find("a.videostream__link")
		if href, ok := linkEl.Attr("href"); ok {
			if !strings.HasPrefix(href, "http") {
				href = "https://rumble.com" + href
			}
			ep.VideoURL = href

			// Extract video ID from path like /v6abcde-title.html
			matches := rumbleVideoIDRegexp.FindStringSubmatch(href)
			if len(matches) > 1 {
				ep.ID = matches[1]
			}
		}

		// Fallback ID
		if ep.ID == "" && ep.VideoURL != "" {
			ep.ID = ep.VideoURL
		}

		// Thumbnail
		imgEl := s.Find("img.thumbnail__image")
		if src, ok := imgEl.Attr("src"); ok {
			ep.Thumbnail = src
		}

		if ep.Title != "" && ep.VideoURL != "" {
			result.Episodes = append(result.Episodes, ep)
			added++
		}
	})

	return result, nil
}

func parseRumbleDuration(durationStr string) (time.Duration, error) {
	parts := strings.Split(durationStr, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return 0, fmt.Errorf("invalid duration format %q", durationStr)
	}

	var hours, minutes, seconds int
	var err error

	switch len(parts) {
	case 2:
		minutes, err = strconv.Atoi(parts[0])
		if err != nil {
			return 0, fmt.Errorf("invalid minutes: %v", err)
		}
		seconds, err = strconv.Atoi(parts[1])
		if err != nil {
			return 0, fmt.Errorf("invalid seconds: %v", err)
		}
	case 3:
		hours, err = strconv.Atoi(parts[0])
		if err != nil {
			return 0, fmt.Errorf("invalid hours: %v", err)
		}
		minutes, err = strconv.Atoi(parts[1])
		if err != nil {
			return 0, fmt.Errorf("invalid minutes: %v", err)
		}
		seconds, err = strconv.Atoi(parts[2])
		if err != nil {
			return 0, fmt.Errorf("invalid seconds: %v", err)
		}
	}

	return time.Duration(hours)*time.Hour +
		time.Duration(minutes)*time.Minute +
		time.Duration(seconds)*time.Second, nil
}

func NewRumbleBuilder() *RumbleBuilder {
	return &RumbleBuilder{
		client: &http.Client{
			Timeout: 30 * time.Second,
		},
	}
}
