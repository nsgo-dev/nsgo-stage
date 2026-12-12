### Added

- Add `motion.Composition`, drawn frame by frame and rendered without a window to image sequences, stills, GIFs or a preview window. (#1, #2, #20 by @oneo-me)
- Add `motion.Video` to write MP4, MOV and WebM files with an `audio.Sound` as their sound track. (#1, #2, #25 by @oneo-me)
- Add `motion.Series` to join scenes with fade, slide, wipe, zoom, clock wipe or custom transitions. (#15 by @oneo-me)
- Add `motion.OpenClip` and `Frame.Clip` to show video files in a composition. (#12 by @oneo-me)
- Add shapes with rounded corners, path morphing, and seeded noise and random numbers. (#16 by @oneo-me)
- Add captions from SRT, WebVTT or word timings, grouped into pages by count, duration or width. (#19 by @oneo-me)
- Lay out text with the platform's text engine, with fonts added by `motion.RegisterFont`. (#13, #23 by @oneo-me)
- Add `motion.MotionBlur` and `motion.ProgressBar`. (#1, #2, #18, #28 by @oneo-me)
- Add `Frame.Picture` to composite unchanging drawings, canvas shaders included, on the GPU, and rasterize frames in parallel, so renders run many times faster. (#24, #29, #30, #49 by @oneo-me)
