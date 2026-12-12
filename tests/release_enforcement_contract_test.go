package tests

import (
	"os"
	"sort"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// TestReleaseEnforcementContract is the BIDIRECTIONAL enforcement audit (#980).
//
// The #978/#980 hollow-gate class is that a mandatory ACCEPTANCE test can exist
// and pass yet be wired into no authorization gate — so missing/failed evidence
// cannot block merge or release. TestCIGateHasNoHollowDependencies audits the
// FORWARD direction (every ci-gate dependency is aggregated). That is necessary
// but NOT sufficient: it cannot detect an acceptance that is absent as a
// dependency entirely — exactly how the standalone clean-room slipped through in
// #980 (green workflow, enforced nowhere).
//
// This test audits the OTHER direction: it starts from the canonical set of
// mandatory acceptances that the release-acceptance contract
// (docs/release/acceptance-contract.md, specifications/release-acceptance-gates.md)
// requires, and proves each is actually enforced — present as a gate/dependency
// in the real workflows, not merely implemented. It reads the real workflow
// files, so it cannot drift from what CI/qualification runs.
//
// Updating the contract WITHOUT wiring the enforcement (or vice versa) turns
// this test red.
func TestReleaseEnforcementContract(t *testing.T) {
	// --- Canonical mandatory RELEASE gates (release authorization) ------------
	// Every entry MUST be in qualify-candidate.yml's MANDATORY_GATES, be emitted
	// by a gate job, and have that job fanned into the fail-closed aggregator.
	// G6_PVC (#961), G_HELM_HET (#976/#978) and G_CLEANROOM (#947/#980) are the
	// recovery additions beyond the base G1–G6.
	requiredReleaseGates := []string{"G1", "G2", "G3", "G4", "G5", "G6", "G6_PVC", "G_HELM_HET", "G_CLEANROOM"}

	// --- Canonical mandatory PRE-MERGE acceptance jobs ------------------------
	// Heavy behavioural installs/runtime proofs that MUST block a merge: the
	// three standalone clean-room installation methods (#947) and the
	// heterogeneous Helm runtime (#976). Each MUST be a ci.yml job AND a ci-gate
	// dependency (TestCIGateHasNoHollowDependencies then proves it is aggregated).
	requiredMergeAcceptance := []string{"docker-cleanroom", "helm-cleanroom", "native-cleanroom", "helm-heterogeneous-runtime"}

	// ---- Release side: qualify-candidate.yml ---------------------------------
	qcRaw, err := os.ReadFile("../.github/workflows/qualify-candidate.yml")
	if err != nil {
		t.Fatalf("read qualify-candidate.yml: %v", err)
	}
	var qc struct {
		Env struct {
			MandatoryGates string `yaml:"MANDATORY_GATES"`
		} `yaml:"env"`
		Jobs map[string]struct {
			Needs flexStrings `yaml:"needs"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(qcRaw, &qc); err != nil {
		t.Fatalf("parse qualify-candidate.yml: %v", err)
	}

	// (1) MANDATORY_GATES must equal the canonical set exactly — neither a
	//     missing required gate nor a silent extra.
	gotGates := map[string]bool{}
	for _, g := range strings.Split(qc.Env.MandatoryGates, ",") {
		if g = strings.TrimSpace(g); g != "" {
			gotGates[g] = true
		}
	}
	wantGates := map[string]bool{}
	for _, g := range requiredReleaseGates {
		wantGates[g] = true
		if !gotGates[g] {
			t.Errorf("qualify-candidate.yml MANDATORY_GATES is missing required gate %q — missing/failed %q evidence would NOT block promotion (#980)", g, g)
		}
	}
	for g := range gotGates {
		if !wantGates[g] {
			t.Errorf("qualify-candidate.yml MANDATORY_GATES has unexpected gate %q not in the canonical contract — update requiredReleaseGates or the workflow", g)
		}
	}

	// (2) Every required gate must be EMITTED by some job (a gate with no
	//     emitter produces no evidence, so the aggregator would always reject —
	//     or, worse, a gate silently never runs). Evidence is emitted either as a
	//     literal `--gate <G>` or via a `for g in <G> ...` loop feeding
	//     `--gate "$g"` (G1/G2 share one job). Collect both forms.
	qcText := string(qcRaw)
	emitted := map[string]bool{}
	for _, line := range strings.Split(qcText, "\n") {
		s := strings.TrimSpace(line)
		if i := strings.Index(s, "--gate "); i >= 0 {
			rest := strings.Fields(s[i+len("--gate "):])
			if len(rest) > 0 && rest[0] != `"$g"` {
				emitted[rest[0]] = true // literal `--gate G4`
			}
		}
		if strings.HasPrefix(s, "for g in ") {
			for _, tok := range strings.Fields(strings.TrimPrefix(s, "for g in ")) {
				emitted[strings.TrimRight(tok, ";")] = true // `for g in G1 G2; do`
			}
		}
	}
	for _, g := range requiredReleaseGates {
		if !emitted[g] {
			t.Errorf("qualify-candidate.yml has no evidence emitter for %q (neither `--gate %s` nor a `for g in ...%s...` loop) — the mandatory gate is declared but never produces evidence (#980)", g, g, g)
		}
	}

	// (3) The digest-bound gate jobs (beyond the base g1-g2/g3/g4/g5/g6 fan-in)
	//     must be in the aggregate's needs so their evidence is fanned in.
	agg, ok := qc.Jobs["aggregate"]
	if !ok {
		t.Fatal("qualify-candidate.yml has no `aggregate` job")
	}
	aggNeeds := map[string]bool{}
	for _, n := range agg.Needs {
		aggNeeds[n] = true
	}
	for _, job := range []string{"g6-k8s-pvc", "helm-het-runtime", "cleanroom"} {
		if !aggNeeds[job] {
			t.Errorf("qualify-candidate.yml aggregate.needs is missing %q — its gate evidence is never fanned into the decision (#980)", job)
		}
	}

	// ---- Merge side: ci.yml --------------------------------------------------
	ciRaw, err := os.ReadFile("../.github/workflows/ci.yml")
	if err != nil {
		t.Fatalf("read ci.yml: %v", err)
	}
	var wf ciWorkflow
	if err := yaml.Unmarshal(ciRaw, &wf); err != nil {
		t.Fatalf("parse ci.yml: %v", err)
	}
	gate, ok := wf.Jobs["ci-gate"]
	if !ok {
		t.Fatal("ci.yml has no ci-gate job")
	}
	gateNeeds := map[string]bool{}
	for _, n := range gate.Needs {
		gateNeeds[n] = true
	}
	for _, job := range requiredMergeAcceptance {
		if _, defined := wf.Jobs[job]; !defined {
			t.Errorf("ci.yml defines no job %q — a mandatory pre-merge acceptance is absent (#980)", job)
		}
		if !gateNeeds[job] {
			t.Errorf("ci.yml ci-gate.needs is missing %q — a mandatory pre-merge acceptance is not a gate dependency, so its failure cannot block merge (#980)", job)
		}
	}

	if t.Failed() {
		sort.Strings(requiredReleaseGates)
		t.Logf("canonical mandatory release gates: %v", requiredReleaseGates)
		t.Logf("canonical mandatory pre-merge acceptance jobs: %v", requiredMergeAcceptance)
	}
}
