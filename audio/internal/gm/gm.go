// Package gm holds GeneralUser GS 2.0.3 by S. Christian Collins, the
// General MIDI SoundFont whose recorded samples audio's instruments play
// by default. LICENSE.txt beside it is its license; updates are at
// https://www.schristiancollins.com.
package gm

import _ "embed"

// SoundFont is the SoundFont file's bytes.
//
//go:embed GeneralUser-GS.sf2
var SoundFont []byte
