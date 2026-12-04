package engine

import "github.com/nsgo-dev/nsgo-stage/audio/internal/score"

// soundVoice plays a score.SoundEvent's recorded audio to its end. It
// ignores note releases and the pedal: a sound plays as recorded.
type soundVoice struct {
	m       voiceMeta
	snd     *score.SoundEvent
	pos     float64 // Position in the sound's frames.
	step    float64 // Sound frames per output frame.
	stopped bool
}

func newSoundVoice(snd *score.SoundEvent, sampleRate int, meta voiceMeta) *soundVoice {
	return &soundVoice{m: meta, snd: snd, pos: float64(snd.Start), step: float64(snd.Rate) / float64(sampleRate) * snd.Speed}
}

func (v *soundVoice) meta() *voiceMeta                    { return &v.m }
func (v *soundVoice) release()                            {}
func (v *soundVoice) forceRelease()                       { v.stopped = true }
func (v *soundVoice) active() bool                        { return !v.stopped && v.pos < float64(v.snd.End) }
func (v *soundVoice) releasing() bool                     { return false }
func (v *soundVoice) level() float64                      { return v.snd.Volume }
func (v *soundVoice) reverbSendOverride() (float64, bool) { return 0, false }

// renderSample returns the sound at the voice's position, between its
// frames where the position falls between them, and moves on.
func (v *soundVoice) renderSample() (float64, float64) {
	if !v.active() {
		return 0, 0
	}
	src := v.snd.Samples
	i := int(v.pos)
	t := v.pos - float64(i)
	j := min(i+1, v.snd.End-1)
	l := float64(src[2*i]) + (float64(src[2*j])-float64(src[2*i]))*t
	r := float64(src[2*i+1]) + (float64(src[2*j+1])-float64(src[2*i+1]))*t
	v.pos += v.step
	return l * v.snd.Volume, r * v.snd.Volume
}
