// Package redgifs reads clips from the RedGifs API.
package redgifs

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gamingeek999/silo-plugin-metadata-redgifs/internal/web"
)

const Base = "https://api.redgifs.com"

type Clip struct {
	ID          string   `json:"id"`
	Description string   `json:"description"`
	Created     int64    `json:"createDate"`
	Duration    float64  `json:"duration"` // seconds
	Width       int      `json:"width"`
	Height      int      `json:"height"`
	Type        int      `json:"type"` // 1 is a video, 2 a picture
	Tags        []string `json:"tags"`
	UserName    string   `json:"userName"`
	URLs        struct {
		Poster    string `json:"poster"`
		Thumbnail string `json:"thumbnail"`
	} `json:"urls"`
	User User `json:"-"`
}

type User struct {
	Name     string `json:"name"`
	Photo    string `json:"profileImageUrl"`
	Verified bool   `json:"verified"`
	Studio   bool   `json:"studio"`
}

type Client struct {
	site *web.Site

	mu      sync.Mutex
	token   string
	expires time.Time
	seen    map[string]seen
}

// seen spares the site: Silo asks for the same clip's search result, details
// and pictures one after another.
type seen struct {
	clip  *Clip // nil if there is none
	until time.Time
}

const (
	keep    = 10 * time.Minute
	maxSeen = 500
	// The site's guest tokens last a day.
	tokenLife = 20 * time.Hour
)

func New(base string, gap time.Duration) *Client {
	return &Client{site: web.New(base, gap), seen: map[string]seen{}}
}

func (c *Client) signIn(ctx context.Context, renew string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token != "" && c.token != renew && time.Now().Before(c.expires) {
		return c.token, nil
	}
	body, err := c.site.Do(ctx, "GET", "/v2/auth/temporary", nil, nil)
	if err != nil {
		return "", err
	}
	var r struct{ Token string }
	if err := json.Unmarshal([]byte(body), &r); err != nil {
		return "", err
	}
	if r.Token == "" {
		return "", errors.New("RedGifs gave no guest token")
	}
	c.token, c.expires = r.Token, time.Now().Add(tokenLife)
	return c.token, nil
}

func (c *Client) get(ctx context.Context, ref string, into any) error {
	var body string
	var token string
	var err error
	for range 2 {
		if token, err = c.signIn(ctx, token); err != nil {
			return err
		}
		body, err = c.site.Do(ctx, "GET", ref, nil, map[string]string{"Authorization": "Bearer " + token})
		if !errors.Is(err, web.ErrUnauthorized) {
			break // else the token was withdrawn early: get another, once
		}
	}
	if err != nil {
		return err
	}
	return json.Unmarshal([]byte(body), into)
}

// Clip returns a clip, or nil if the site has none by that ID.
func (c *Client) Clip(ctx context.Context, id string) (*Clip, error) {
	id = strings.ToLower(id) // the API knows no other form
	c.mu.Lock()
	s, ok := c.seen[id]
	c.mu.Unlock()
	if ok && time.Now().Before(s.until) {
		return s.clip, nil
	}
	var r struct {
		Gif  *Clip `json:"gif"`
		User *User `json:"user"`
	}
	err := c.get(ctx, "/v2/gifs/"+url.PathEscape(id)+"?users=yes", &r)
	if err != nil && !errors.Is(err, web.ErrNotFound) {
		return nil, err
	}
	if r.Gif != nil && r.User != nil {
		r.Gif.User = *r.User
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.seen) >= maxSeen {
		clear(c.seen)
	}
	c.seen[id] = seen{r.Gif, time.Now().Add(keep)}
	return r.Gif, nil
}

// Search returns videos for a few words, as the site ranks them.
func (c *Client) Search(ctx context.Context, words string) ([]*Clip, error) {
	return c.list(ctx, "/v2/gifs/search?count=20&query="+url.QueryEscape(words))
}

// Others returns a few more videos by a clip's creator or, when there are
// none, with its main tag.
func (c *Client) Others(ctx context.Context, clip *Clip) ([]*Clip, error) {
	not := func(clips []*Clip, err error) ([]*Clip, error) {
		return slices.DeleteFunc(clips, func(o *Clip) bool { return o.ID == clip.ID }), err
	}
	if clip.UserName != "" {
		others, err := not(c.list(ctx, "/v2/users/"+url.PathEscape(clip.UserName)+"/search?order=new&count=4"))
		if err != nil || len(others) > 0 {
			return others, err
		}
	}
	words := "amateur"
	if len(clip.Tags) > 0 {
		words = clip.Tags[0]
	}
	return not(c.Search(ctx, words))
}

func (c *Client) list(ctx context.Context, ref string) ([]*Clip, error) {
	var r struct{ Gifs []*Clip }
	if err := c.get(ctx, ref, &r); err != nil && !errors.Is(err, web.ErrNotFound) {
		return nil, err
	}
	return slices.DeleteFunc(r.Gifs, func(g *Clip) bool { return g == nil || g.ID == "" || g.Type == 2 }), nil
}

// Creator is the uploader's name as the site shows it.
func (c *Clip) Creator() string {
	if c.User.Name != "" {
		return c.User.Name
	}
	return c.UserName
}

func (c *Clip) Date() string {
	if c.Created <= 0 {
		return ""
	}
	return time.Unix(c.Created, 0).UTC().Format(time.DateOnly)
}

func (c *Clip) Picture() string {
	if c.URLs.Poster != "" {
		return c.URLs.Poster
	}
	return c.URLs.Thumbnail
}

var (
	urlRE = regexp.MustCompile(`https?://\S+`)
	// Many descriptions only advertise the creator's other pages.
	advertRE = regexp.MustCompile(`(?i)\b(onlyfans|fansly|of|subscri\w*|subs?|link|links|bio|vip|free|profile|telegram|snap\w*|promo|discount|trial)\b`)
)

const maxTitle = 100

// Title is the description's first line, or the main tags when that is
// missing or an advert. Clips have no title of their own.
func (c *Clip) Title(fromFile string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(c.Description), "\n")
	line = strings.Join(strings.Fields(urlRE.ReplaceAllString(line, " ")), " ")
	if wordRE.MatchString(line) && !advertRE.MatchString(line) {
		return shorten(line)
	}
	if fromFile != "" {
		return shorten(fromFile)
	}
	title := strings.Join(c.Tags[:min(3, len(c.Tags))], ", ")
	if title == "" {
		title = "RedGifs clip"
	}
	if by := c.Creator(); by != "" {
		title += " by " + by
	}
	return title
}

func shorten(s string) string {
	r := []rune(s)
	if len(r) <= maxTitle {
		return s
	}
	s = string(r[:maxTitle])
	if i := strings.LastIndex(s, " "); i > maxTitle/2 {
		s = s[:i]
	}
	return strings.TrimRight(s, " ,.;:-") + "…"
}
