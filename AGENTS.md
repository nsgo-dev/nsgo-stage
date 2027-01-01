# NSGo Stage

Timelines cut in Go and rendered to video with NSGo (`motion`), to its sound in pure Go (`audio`) and, optionally, with headless 3D through Kiln (`stage3d`), as modules in one repository. Read [ARCHITECTURE.md](ARCHITECTURE.md) before coding.

## Principles

- Treat [NSGo](https://github.com/nsgo-dev/nsgo) and [nsgo-media](https://github.com/nsgo-dev/nsgo-media) as platforms: build on their `main`, follow NSGo's `AGENTS.md` for Go code, never fork either, and propose what this module needs from them in their repositories.
- Keep every frame and bar deterministic; never add an API that lets a frame or a bar read the wall clock or load data while rendering.
- Keep audio rendering pure Go, and all sound in `audio`: `motion` places sounds in time and leaves mixing them to `audio.Mix`.
- Mark unbuilt designs as goals or open questions; never document them as existing behavior.

## Working with the user

- Confirm with the user before settling an unsettled design question; record it under `Open questions` in [ARCHITECTURE.md](ARCHITECTURE.md) while it waits.
- Commit or push only when the user asks. A request to publish a named version covers its release commit, tags and pushes; preparing a release or editing documents does not.

## Verification

Run the commands in [README Development](README.md#development) and format with `gofmt` before pushing.

## Documentation

- Update a document only when a fact its reader needs changes.
- Write only what code and comments cannot show: purpose, boundaries and reasons, not names, fields, defaults or step-by-step behavior.
- Avoid secondary labels and descriptions that restate a heading or value.
- Keep each document within its budget; check its size after editing it and trim it when it is over.
- Record user-visible outcomes as one-clause bullets crediting each pull request's author, such as `(#12 by @alice)`, in a kebab-case fragment under `changelog.d/` headed by its Keep a Changelog type, never directly in `CHANGELOG.md`.
- Until the first release, fold every change into the capability bullet it shapes.
- At release time, fold `changelog.d/` into `CHANGELOG.md`, and remove the section once its GitHub Release is live.
- Do not keep roadmap files; track planned work in GitHub Issues.
- Repair documents you touch instead of only appending to them.
- Keep documentation on the code branch and reconcile it during merges.
- Keep `README.md` and `docs/readme/README.zh-CN.md` equivalent; everything else, including code comments, is English.
