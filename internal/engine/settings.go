package engine

import (
	"context"
	"maps"

	"github.com/lizhian/oce-go/internal/config"
)

func (s *State) PanelSettings() []config.Setting {
	return s.Models.PanelSettings(s.saved)
}

func (e *Engine) SaveSettings(ctx context.Context, patch config.Overrides) (*State, error) {
	e.configure.Lock()
	defer e.configure.Unlock()
	next := *e.State()
	c, err := next.Settings.ApplySettings(e.base, patch, next.Models.CredentialSettings())
	if err != nil {
		return nil, err
	}
	m, err := next.Models.WithSettings(c)
	if err != nil {
		return nil, err
	}
	// Preserve any unrelated temporary bench values only in the live snapshot.
	next.saved = maps.Clone(next.saved)
	for key, raw := range patch {
		if string(raw) == "null" {
			delete(next.saved, key)
		} else {
			next.saved[key] = raw
		}
	}
	next.Models = m
	next.Settings = c
	next.Generation++
	if err = e.DB.SaveSettings(ctx, patch); err != nil {
		return nil, err
	}
	if next.Settings.Vector.CacheMB != e.State().Settings.Vector.CacheMB {
		e.Index.Resize(c.Vector.CacheMB)
	}
	e.live.Store(&next)
	return &next, nil
}
