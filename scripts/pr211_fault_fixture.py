#!/usr/bin/env python3
"""Build-source overlay for a separate PR211 hosted fault candidate.

No runtime option, DB schema change, service signal, or authorization
substitution. The two fixed completion-boundary failures are compiled
only into a disposable CI candidate, never into the normal build. The
normal installed baseline runs first; all real preconditions and native
postcondition checks remain part of the fault candidate.
"""
import json
from pathlib import Path
import sys


def replace_once(text, old, new):
    if text.count(old) != 1:
        raise ValueError("reviewed completion source anchor changed")
    return text.replace(old, new, 1)


PROJECT = "internal/install/reviewed_project_repair.go"
DISCARD = "internal/install/network_peer_scoped_create_discard.go"


def project_source(source):
    start = """	return completeReviewedProjectRepair(j, r, receipt, func(proveMatch bool) projectRepairEvidence {"""
    before = """	// Dedicated CI fixture: fail once only after the real verified result.
	_, fixtureBefore := os.Lstat(discardJournalPath(receipt.ID, verifiedStage))
	fixtureFault := errors.Is(fixtureBefore, os.ErrNotExist) &&
		(r.Key == "pr211-mcp-project-repair-mcp-interruption" ||
			r.Key == "pr211-mcp-project-repair-local-takeover")
	result, fixtureErr := completeReviewedProjectRepair(j, r, receipt, func(proveMatch bool) projectRepairEvidence {"""
    source = replace_once(source, start, before)
    end = """		return discardJournalWrite(receipt.ID, stage, v)
	})
}"""
    return replace_once(source, end, """		return discardJournalWrite(receipt.ID, stage, v)
	})
	if fixtureErr == nil && fixtureFault {
		return zero, errors.New("PR211_FIXTURE_VERIFIED_PROJECT_REPLY_UNAVAILABLE")
	}
	return result, fixtureErr
}""")


def discard_source(source):
    start = "	return completeReviewedDiscard(j, check, checkAuthority, func() error {"
    return replace_once(source, start, """	// Dedicated CI fixture: preserve the native verified proof, then omit
	// the first settlement. Same-key retry uses the ordinary settle callback.
	_, fixtureBefore := os.Lstat(discardJournalPath(r.OriginalID, "verified"))
	fixtureFault := errors.Is(fixtureBefore, os.ErrNotExist) &&
		((j.Name == "pr211-abandoned-local-interruption" && r.Key == "pr211-discard-original-local-interruption") ||
			(j.Name == "pr211-abandoned-mcp-interruption" && r.Key == "pr211-mcp-discard-mcp-interruption") ||
			(j.Name == "pr211-abandoned-local-takeover" && r.Key == "pr211-mcp-discard-local-takeover"))
	if fixtureFault {
		settle = func(proof state.DiscardCreateProof) (state.RecoveryRecord, error) {
			return state.RecoveryRecord{}, errors.New("PR211_FIXTURE_VERIFIED_DISCARD_SETTLEMENT_UNAVAILABLE")
		}
	}
	return completeReviewedDiscard(j, check, checkAuthority, func() error {""")


def make_overlay(root, directory):
    root, directory = Path(root).resolve(), Path(directory).resolve()
    directory.mkdir(mode=0o700, parents=False, exist_ok=False)
    mapping = {}
    for rel, rewrite in ((PROJECT, project_source), (DISCARD, discard_source)):
        original = root / rel
        replacement = directory / original.name
        replacement.write_text(rewrite(original.read_text()))
        mapping[str(original)] = str(replacement)
    out = directory / "overlay.json"
    out.write_text(json.dumps({"Replace": mapping}, sort_keys=True))
    return out


if __name__ == "__main__":
    if len(sys.argv) != 3:
        raise SystemExit("usage: pr211_fault_fixture.py SOURCE_ROOT NEW_TEMP_DIR")
    print(make_overlay(*sys.argv[1:]))
