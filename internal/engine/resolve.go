package engine

import (
	"context"
	"errors"

	"savehub/internal/adapter"
	"savehub/internal/db"
)

// Resolution is the outcome of mapping a device path onto a game.
//
// SaveHub's view is organised by system and game, independently of how a
// frontend lays out folders. One core folder can hold saves for several
// systems (RetroArch's "Gambatte" folder holds both Game Boy and Game Boy
// Color saves), so a path may match adapters of several systems. The system
// is then decided by the game registry: the system in which the filename stem
// is a registered game (canonical name or alias). Nothing is guessed.
type Resolution struct {
	Match     adapter.Match
	Game      db.Game
	Found     bool
	Systems   []string // candidate systems (when not found or ambiguous)
	Ambiguous bool     // the stem is a registered game in more than one candidate system
}

// ResolveMatches picks the interpretation of a path whose stem resolves to a
// game. matches must be non-empty (adapter.Matcher.MatchAll order).
func ResolveMatches(ctx context.Context, q db.DBTX, matches []adapter.Match) (Resolution, error) {
	r := Resolution{Match: matches[0]}
	seen := map[string]bool{}
	var hits []Resolution
	for _, m := range matches {
		sys := m.Adapter.SystemID
		if seen[sys] {
			continue
		}
		seen[sys] = true
		r.Systems = append(r.Systems, sys)
		var g db.Game
		var err error
		if m.Stem == "" && m.CRC != "" {
			g, err = db.ResolveCRC(ctx, q, sys, m.CRC) // folder keyed by ROM checksum
		} else {
			g, err = db.ResolveStem(ctx, q, sys, m.Stem)
		}
		if errors.Is(err, db.ErrNotFound) {
			continue
		}
		if err != nil {
			return r, err
		}
		hits = append(hits, Resolution{Match: m, Game: g, Found: true})
	}
	switch len(hits) {
	case 0:
		return r, nil
	case 1:
		hits[0].Systems = r.Systems
		return hits[0], nil
	default:
		r.Ambiguous = true
		return r, nil
	}
}
