# Lesson execution harness v1

Animated and interactive lesson slide generation share the existing authenticated slide handler.
The LLM may propose an optional execution request alongside the original slide fields. The
server validates and executes the request; the model cannot supply trusted execution results.
The response adds an optional `executedArtifact` with a versioned request, computed result,
controls, metrics, bounds and notes. Existing non-execution slides remain supported.

| Tool | Supported inputs |
| --- | --- |
| calculation | add, subtract, multiply, divide, power, square root |
| function_plot | quadratic polynomial coefficients and x-domain |
| projectile | initial speed, angle, gravity |
| diagram | labelled nodes and edges |
| map | labelled longitude/latitude coordinates |

The runtime is a bounded, dependency-free Go registry, not a general-purpose code sandbox.
It has no shell, filesystem, network or user-supplied code access. Maps plot supplied coordinates;
they do not verify locations, calculate routes or provide geographic basemaps.

Authenticated POST /lessons/artifacts/execute accepts the same execution request and returns
a computed artifact without a model invocation. The frontend uses it for learner adjustments.
Invalid requests return the existing API error format. No database migration, new secret or
provider configuration is required. The detailed slide cache is versioned to avoid returning
pre-harness artifacts.

Deploy Agent Core before the classroom frontend. Existing lessons without an execution result
continue to use their current renderer. Verify both animated and interactive generation using
an authenticated account, then change a numeric input and confirm recomputation, and verify
that automatic prompt capture (if enabled) records the completed artifact. Existing generation
scheduling and rendering are otherwise unchanged.

## Browser playback

Agent Core emits a versioned `displayPlan` on each structured slide or inside its
`executedArtifact`. Recalculation returns a fresh plan with the result. The server
chooses the strategy, places geometry in an 800-unit-wide viewport, and sets
step start times (`at`) and durations (`ms`) in milliseconds. Projectile frames
contain x, y and normalized path length so the moving point follows the stroke.

The player accepts only supported `display-v1` operations. It draws SVG geometry
and renders structured rows with HTML. If any chapter lacks a supported plan,
the entire lesson uses the legacy canvas player. Check the local frontend at
`/try?topic=motion` for a prerecorded harness example. Inspect
`.display-stage[data-strategy]` for projectile, chart and table in sequence.

Optional chapter cues use millisecond intervals [at, until), a plain text caption
and zero-based focus indices into steps. The same playback clock drives the
drawing and the cue. A sampled path can request a midpoint hold (holdMs,
included in ms) and projection guides (project). Reduced motion displays the
complete drawing and the full sequence of captions. Network focus is limited
to twelve connections and automatic bar comparisons to single-series charts.
