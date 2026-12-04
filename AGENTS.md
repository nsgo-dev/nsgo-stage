# NSGo Motion

Go compositions rendered to video with NSGo (`motion`) and to music with a pure-Go synthesizer (`music`), two modules in one repository. Read [ARCHITECTURE.md](ARCHITECTURE.md) before coding.

## Principles

- Treat [NSGo](https://github.com/nsgo-dev/nsgo) and [nsgo-media](https://github.com/nsgo-dev/nsgo-media) as platforms: follow NSGo's `AGENTS.md` for Go code, never fork either, and propose what this module needs from them in their repositories.
- Keep every frame and bar deterministic; never add an API that lets a frame or a bar read the wall clock or load data while rendering.
- Keep music synthesis pure Go, and all sound in `music`: `motion` takes a `music.Sound` and never mixes audio itself.
- Mark unbuilt designs as goals or open questions; never document them as existing behavior.

## Working with the user

- Confirm with the user before choosing an answer to an open question in [ARCHITECTURE.md](ARCHITECTURE.md#open-questions).
- Commit or push only when the user asks.

## Verification

Run the commands in [README Development](README.md#development) and format with `gofmt` before pushing.

## Documentation

- Update a document only when a fact its reader needs changes.
- Write only what code and comments cannot show: purpose, boundaries and reasons, not names, fields, defaults or step-by-step behavior.
- Avoid secondary labels and descriptions that restate a heading or value.
- Keep each document within its budget; check its size after editing it and trim it when it is over.
- Record user-visible outcomes as one-clause bullets crediting each pull request's author, such as `(#12 by @alice)`, in a kebab-case fragment under `changelog.d/`, never directly in `CHANGELOG.md`.
- At release time, fold `changelog.d/` into `CHANGELOG.md`, and remove the section once its GitHub Release is live.
- Do not keep roadmap files; track planned work in GitHub Issues.
- Repair documents you touch instead of only appending to them.
- Keep `README.md` and `README.zh-CN.md` equivalent; everything else, including code comments, is English.
