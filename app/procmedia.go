package app

import (
	"context"
	"fmt"
	"slices"
	"sync"

	registry "github.com/nina-ai-dev/nina-live/plugin"
)

// A plugin's own process may bring her screen's videos and her albums' picker (the user, 2026-12-04: Google's plugin
// a process, its YouTube and Photos with it): its plugin.yaml says process: {media: [videos, photos]}, and its MCP
// server has her own tools for them (never her tasks'):
//
//	nina_videos_search   {words, n}      → {videos: [{id, title, channel}]}
//	nina_videos_playlist {name}          → {id, title}
//	nina_photos_new      {}              → {ID, URI, Done, Expires}   (a picking session)
//	nina_photos_picking  {id}            → the same
//	nina_photos_copy     {id, album}     → {copied}
//
// Her tools are made at her start, before the processes are; so each call finds the process then (its address as
// her procs have it), and a process not up yet is an error of that call only.

// mediaPlugin: the first listed plugin whose process brings that media ("videos", "photos"); "" none.
func mediaPlugin(listed []Plugin, kind string) string {
	for _, p := range listed {
		if p.Path == "" {
			continue
		}
		proc, _, ok, _ := pluginProcess(expand(p.Path)) // what it declares (its binary missing: its start says so)
		if ok && slices.Contains(proc.Media, kind) {
			return p.Name
		}
	}
	return ""
}

// procMedia: one plugin's process as her videos and photos.
type procMedia struct {
	name  string
	procs func() *procs // hers, once made

	mu  sync.Mutex
	rh  *remoteHome // its MCP client (remoteHome's call: JSON answers, a lost session opened again)
	url string
}

func (m *procMedia) call(ctx context.Context, tool string, args map[string]any, out any) error {
	var addr string
	if p := m.procs(); p != nil {
		addr = p.addr(m.name)
	}
	if addr == "" {
		return fmt.Errorf("%s is not running", m.name)
	}
	url := "http://" + addr + "/mcp"
	m.mu.Lock()
	if m.rh == nil || m.url != url { // started again elsewhere
		m.rh, m.url = &remoteHome{name: m.name, url: url}, url
	}
	rh := m.rh
	m.mu.Unlock()
	return rh.call(ctx, tool, args, out)
}

// Search: registry.Videos.
func (m *procMedia) Search(ctx context.Context, words string, n int) ([]registry.Video, error) {
	var r struct {
		Videos []registry.Video `json:"videos"`
	}
	err := m.call(ctx, "nina_videos_search", map[string]any{"words": words, "n": n}, &r)
	return r.Videos, err
}

// Playlist: registry.Videos.
func (m *procMedia) Playlist(ctx context.Context, name string) (string, string, error) {
	var r struct{ ID, Title string }
	err := m.call(ctx, "nina_videos_playlist", map[string]any{"name": name}, &r)
	return r.ID, r.Title, err
}

// NewPicking: registry.Photos.
func (m *procMedia) NewPicking(ctx context.Context) (registry.PickerSession, error) {
	var s registry.PickerSession
	err := m.call(ctx, "nina_photos_new", nil, &s)
	return s, err
}

// Picking: registry.Photos.
func (m *procMedia) Picking(ctx context.Context, id string) (registry.PickerSession, error) {
	var s registry.PickerSession
	err := m.call(ctx, "nina_photos_picking", map[string]any{"id": id}, &s)
	return s, err
}

// CopyPicked: registry.Photos.
func (m *procMedia) CopyPicked(ctx context.Context, id, album string) (int, error) {
	var r struct {
		Copied int `json:"copied"`
	}
	err := m.call(ctx, "nina_photos_copy", map[string]any{"id": id, "album": album}, &r)
	return r.Copied, err
}
