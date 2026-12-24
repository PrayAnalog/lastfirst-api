package youtube

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
	"time"

	"google.golang.org/api/googleapi"
	"google.golang.org/api/option"
	yt "google.golang.org/api/youtube/v3"
)

var (
	ErrNotFound      = errors.New("playlist not found or private")
	ErrQuotaExceeded = errors.New("YouTube API quota exceeded, try again later")
)

const ReverseTitlePrefix = "[Reversed] "

// PageSize is how many items playlistItems.list returns per page; each page
// costs one YouTube API quota unit.
const PageSize = 50

type Item struct {
	VideoID     string     `json:"videoId"`
	Title       string     `json:"title"`
	PublishedAt *time.Time `json:"publishedAt"`
}

type Playlist struct {
	ID           string
	Title        string
	ChannelTitle string
	ItemCount    int64
}

type Client struct {
	svc *yt.Service
}

type apiKeyTransport struct {
	key string
}

type callCounterKey struct{}

func WithCallCounter(ctx context.Context, n *atomic.Int64) context.Context {
	return context.WithValue(ctx, callCounterKey{}, n)
}

func (t apiKeyTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if n, ok := req.Context().Value(callCounterKey{}).(*atomic.Int64); ok && req.Context().Err() == nil {
		n.Add(1)
	}
	req = req.Clone(req.Context())
	req.Header.Set("X-Goog-Api-Key", t.key)
	return http.DefaultTransport.RoundTrip(req)
}

func New(ctx context.Context, apiKey string) (*Client, error) {
	svc, err := yt.NewService(ctx, option.WithHTTPClient(&http.Client{Transport: apiKeyTransport{key: apiKey}}))
	if err != nil {
		return nil, err
	}
	return &Client{svc: svc}, nil
}

// FetchPlaylistMeta costs a single quota unit and reports the playlist's
// item count, so the caller can work out the cost of FetchPlaylistItems
// before spending it.
func (c *Client) FetchPlaylistMeta(ctx context.Context, id string) (*Playlist, error) {
	res, err := c.svc.Playlists.List([]string{"snippet", "contentDetails"}).Id(id).Context(ctx).Do()
	if err != nil {
		return nil, apiErr(err)
	}
	if len(res.Items) == 0 {
		return nil, ErrNotFound
	}
	it := res.Items[0]
	return &Playlist{ID: id, Title: it.Snippet.Title, ChannelTitle: it.Snippet.ChannelTitle, ItemCount: it.ContentDetails.ItemCount}, nil
}

// FetchPlaylistItems costs one quota unit per page and calls claim before
// requesting each one, stopping at the first error it returns.
func (c *Client) FetchPlaylistItems(ctx context.Context, id string, claim func() error) ([]Item, error) {
	if err := claim(); err != nil {
		return nil, err
	}
	var items []Item
	call := c.svc.PlaylistItems.List([]string{"snippet", "contentDetails"}).PlaylistId(id).MaxResults(PageSize)
	err := call.Pages(ctx, func(page *yt.PlaylistItemListResponse) error {
		for _, it := range page.Items {
			item := Item{VideoID: it.ContentDetails.VideoId, Title: it.Snippet.Title}
			if t, err := time.Parse(time.RFC3339, it.ContentDetails.VideoPublishedAt); err == nil {
				item.PublishedAt = &t
			}
			items = append(items, item)
		}
		if page.NextPageToken != "" {
			return claim()
		}
		return nil
	})
	if err != nil {
		return nil, apiErr(err)
	}
	return items, nil
}

func ReverseTitle(sourceTitle string) string {
	return ReverseTitlePrefix + sourceTitle
}

func Reversed(items []Item) []string {
	var ids []string
	for i := len(items) - 1; i >= 0; i-- {
		if items[i].PublishedAt != nil {
			ids = append(ids, items[i].VideoID)
		}
	}
	return ids
}

func apiErr(err error) error {
	var gerr *googleapi.Error
	if errors.As(err, &gerr) && gerr.Code == 403 {
		for _, e := range gerr.Errors {
			if e.Reason == "quotaExceeded" {
				return ErrQuotaExceeded
			}
		}
	}
	return err
}
