### Fixed

- Allocate fresh `RenderNode`s per Android backdrop draw pass instead of reusing pooled nodes across frames, preventing HWUI `RenderThread` stack overflows from cyclic `RenderNode` references when a backdrop container redraws while a nested backdrop descendant stays cached (by @henry-wm).
