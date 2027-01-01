package llm

import (
	"encoding/json"
	"io"
	"net/http"
	"time"

	"agent-core/internal/lessonharness"
)

// Keep the existing slide contract, but allow the model to propose one bounded
// tool request. The result is computed by Agent Core, never copied from the model.
const lessonExecutionPrompt = `

VISUAL TEACHING (one primary visual per slide)
Show the process, structure or change the learner needs to understand.
Prefer execution for numeric experiments, plots, maps and simulations.
For qualitative topics use a connected diagram, chart, timeline, sketch or
another structured pedagogicalDiagram. Teach one relationship at a time. Start with the known quantities, reveal
the change, then show its consequence. Use 2-5 nodes, short labels (ideally
under 15 characters), and sparse connectors. Keep explanations outside
the picture. Leave room around shapes and keep axis labels concise.
Never output displayPlan or drawing code. The server builds display instructions.
For a topic that benefits from a real calculation, plot, trajectory, relationship
diagram or coordinate map, include an additional top-level "execution" object.
Do not emit executedArtifact, computed arrays, code, scripts, shell commands or URLs.
Use only these exact request examples (choose one, adapt its numbers/names):
{"kind":"calculation","title":"Calculate a value","params":{"operation":"multiply","a":6,"b":7}}
{"kind":"function_plot","title":"Quadratic function","params":{"a":1,"b":0,"c":0,"xMin":-5,"xMax":5}}
{"kind":"projectile","title":"Projectile trajectory","params":{"speed":20,"angle":45,"gravity":9.81}}
{"kind":"diagram","title":"Architecture","params":{"nodes":[{"id":"a","label":"Design"},{"id":"b","label":"Construction"}],"edges":[{"from":"a","to":"b","label":"specifies"}]}}
{"kind":"map","title":"Locations","params":{"nodes":[{"id":"a","label":"Example location","lat":0,"lon":0}],"edges":[]}}
Allowed calculation operations: add, subtract, multiply, divide, power, sqrt.
Use finite numeric inputs, a and b within ±10000 (power exponent within ±10);
sqrt only requires nonnegative a. Never divide by zero. Polynomial coefficients
within ±20; x domain within ±100, increasing by at least 0.01.
Projectile speed 1–100 m/s, angle 5–85 degrees, gravity 0.1–30 m/s².
Diagrams/maps 1–12 unique IDs, at most 24 edges referencing existing IDs.
Map latitude ±90 and longitude ±180; do not claim unverified coordinates are facts.
Maintain required existing slide/scene fields. When using execution, prefer
demoPlan.kind NONE and omit imageUrl, equations, sketchPath and pedagogicalDiagram
because the renderer will use the computed artifact instead. Explanations must
describe the method and not invent the result; the harness computes it.
For topics without an appropriate tool, omit execution. Use the
existing demo modalities instead. Do not force an irrelevant calculation.
`

func executeLessonArtifact(input interface{}) (lessonharness.Result, error) {
	raw, err := json.Marshal(input)
	if err != nil {
		return lessonharness.Result{}, err
	}
	return lessonharness.Execute(raw)
}

var lessonArtifactLimiter = newAnimatedRateLimiter(120, time.Minute)

// lessonArtifactExecutionHandler is authenticated by registerHandlers. It invokes
// no LLM and needs no provider API key. The tools are pure, bounded computations.
func lessonArtifactExecutionHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAnimatedError(w, http.StatusMethodNotAllowed, "INVALID_REQUEST", "method not allowed")
		return
	}
	if !hasJSONContentType(r) {
		writeAnimatedError(w, http.StatusBadRequest, "INVALID_REQUEST", "content-type must be application/json")
		return
	}
	if !lessonArtifactLimiter.allow(rateLimitKey(r)) {
		writeAnimatedError(w, http.StatusTooManyRequests, "RATE_LIMITED", "try again shortly")
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, lessonharness.MaxRequestBytes))
	if err != nil {
		writeAnimatedError(w, http.StatusBadRequest, "INVALID_REQUEST", "execution request is too large")
		return
	}
	result, err := lessonharness.Execute(raw)
	if err != nil {
		writeAnimatedError(w, http.StatusBadRequest, "INVALID_ARTIFACT", err.Error())
		return
	}
	writeAnimatedJSON(w, http.StatusOK, result)
}
