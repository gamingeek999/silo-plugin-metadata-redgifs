// Command redgifs is a Silo metadata plugin for clips from redgifs.com.
package main

import (
	"context"
	_ "embed"
	"math"
	"strconv"
	"strings"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/structpb"

	pluginv1 "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginproto/silo/plugin/v1"
	"github.com/Silo-Server/silo-plugin-sdk/pkg/pluginsdk/runtime"

	"github.com/gamingeek999/silo-plugin-metadata-redgifs/internal/redgifs"
)

const id = "redgifs" // the manifest's capability ID

var version string // set at build time

//go:embed manifest.json
var manifestJSON []byte

func main() {
	runtime.ServeManifestWithOptions(manifestJSON, version, runtime.CapabilityServers{
		MetadataProvider: &server{api: redgifs.New(redgifs.Base, time.Second)},
	})
}

type server struct {
	pluginv1.UnimplementedMetadataProviderServer
	api *redgifs.Client
}

const (
	maxGenres = 15
	maxFound  = 10 // results of a search by words
	maxOthers = 3  // results next to a match
)

func isMovie(t string) bool {
	t = strings.ToLower(strings.TrimSpace(t))
	return t == "" || t == "movie" || t == "movies"
}

// failed marks an outage as temporary, so Silo tries the file again later.
func failed(err error) error {
	if err == nil {
		return nil
	}
	return status.Error(codes.Unavailable, err.Error())
}

func ids(ref string) *structpb.Struct {
	return &structpb.Struct{Fields: map[string]*structpb.Value{id: structpb.NewStringValue(ref)}}
}

func year(date string) int32 {
	if len(date) < 4 {
		return 0
	}
	y, _ := strconv.Atoi(date[:4])
	return int32(y)
}

func result(c *redgifs.Clip, itemType string) *pluginv1.ProviderSearchResult {
	return &pluginv1.ProviderSearchResult{ProviderId: c.ID, ProviderIds: ids(c.ID), ItemType: itemType,
		Title: c.Title(""), Year: year(c.Date()), Overview: c.Description, ImageUrl: c.Picture()}
}

func (s *server) Search(ctx context.Context, req *pluginv1.SearchMetadataRequest) (*pluginv1.SearchMetadataResponse, error) {
	resp := &pluginv1.SearchMetadataResponse{}
	if !isMovie(req.GetItemType()) {
		return resp, nil
	}
	if ref := req.GetProviderIds().GetFields()[id].GetStringValue(); ref != "" {
		c, err := s.api.Clip(ctx, ref)
		if err != nil {
			return nil, failed(err)
		}
		if c != nil {
			resp.Results = append(resp.Results, result(c, req.GetItemType()))
			return resp, nil
		}
	}
	for _, ref := range redgifs.IDs(req.GetQuery()) {
		c, err := s.api.Clip(ctx, ref)
		if err != nil {
			return nil, failed(err)
		}
		if c == nil {
			continue
		}
		r := result(c, req.GetItemType())
		// The ID settles that this name is this clip. Silo compares titles and
		// would not see it.
		r.TitleAliases = []*pluginv1.TitleAlias{{Title: req.GetQuery(), Kind: "alternate"}}
		// Silo refuses a movie provider's only result unless it has a TMDB, TVDB
		// or IMDb ID, but takes one that is well ahead of others.
		others, err := s.api.Others(ctx, c)
		if err != nil {
			return nil, failed(err)
		}
		resp.Results = append(append(resp.Results, r), options(others, maxOthers, req.GetItemType())...)
		return resp, nil
	}
	if words := redgifs.Wanted(req.GetQuery()); words != "" {
		found, err := s.api.Search(ctx, words)
		if err != nil {
			return nil, failed(err)
		}
		resp.Results = options(found, maxFound, req.GetItemType())
	}
	return resp, nil
}

// options are clips for a person to pick from. The addition to the title also
// keeps Silo from taking one by itself because a short description fits.
func options(clips []*redgifs.Clip, most int, itemType string) []*pluginv1.ProviderSearchResult {
	var results []*pluginv1.ProviderSearchResult
	for _, c := range clips[:min(len(clips), most)] {
		r := result(c, itemType)
		r.Title += " (RedGifs, " + c.Creator() + ", " + c.ID + ")"
		results = append(results, r)
	}
	return results
}

func (s *server) clip(ctx context.Context, itemType, ref string, refs *structpb.Struct) (*redgifs.Clip, error) {
	if ref == "" {
		ref = refs.GetFields()[id].GetStringValue()
	}
	if ref == "" || !isMovie(itemType) {
		return nil, nil
	}
	c, err := s.api.Clip(ctx, ref)
	return c, failed(err)
}

func (s *server) GetMetadata(ctx context.Context, req *pluginv1.GetMetadataRequest) (*pluginv1.GetMetadataResponse, error) {
	c, err := s.clip(ctx, req.GetItemType(), req.GetProviderId(), req.GetProviderIds())
	if err != nil || c == nil {
		return &pluginv1.GetMetadataResponse{}, err
	}
	item := &pluginv1.MetadataItem{
		ProviderId: c.ID, ProviderIds: ids(c.ID), ItemType: req.GetItemType(),
		Title: c.Title(redgifs.FileTitle(req.GetFilePath(), c.ID)), Overview: c.Description,
		Year: year(c.Date()), ReleaseDate: c.Date(), Runtime: int32(math.Round(c.Duration / 60)),
		Genres: c.Tags[:min(len(c.Tags), maxGenres)], ContentRating: "XXX", PosterPath: c.Picture(), BackdropPath: backdrop(c),
	}
	if by := c.Creator(); by != "" {
		item.Studios = []string{by}
		// Only the site's verified creators show themselves; anyone else may
		// have uploaded somebody else's clip.
		if c.User.Verified && !c.User.Studio {
			item.People = []*pluginv1.PersonRecord{{Name: by, Kind: "Actor", PhotoPath: c.User.Photo}}
		}
	}
	return &pluginv1.GetMetadataResponse{Item: item}, nil
}

// backdrop is the picture again, unless the clip was filmed upright.
func backdrop(c *redgifs.Clip) string {
	if c.Height > c.Width {
		return ""
	}
	return c.Picture()
}

func (s *server) GetImages(ctx context.Context, req *pluginv1.GetImagesRequest) (*pluginv1.GetImagesResponse, error) {
	resp := &pluginv1.GetImagesResponse{}
	c, err := s.clip(ctx, req.GetItemType(), req.GetProviderId(), req.GetProviderIds())
	if err != nil || c == nil {
		return resp, err
	}
	if p := c.Picture(); p != "" {
		resp.Images = append(resp.Images, &pluginv1.ImageRecord{Kind: "poster", Url: p})
	}
	if b := backdrop(c); b != "" {
		resp.Images = append(resp.Images, &pluginv1.ImageRecord{Kind: "backdrop", Url: b})
	}
	return resp, nil
}
