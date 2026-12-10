package main

import (
	"os"
	"testing"
)

func TestRetrieveScopesCandidatesAndCitations(t *testing.T) {
	f := makeEvalFixture(t)
	search := func(rev, scope, mode, query string) retrievalResult {
		t.Helper()
		raw, err := run([]string{"retrieve", "revision", rev, scope, mode, query})
		if err != nil {
			t.Fatal(err)
		}
		var r retrievalResult
		if err := decode(raw, &r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	offline := search("offline", "subsystem-platform", "all", "PROVISIONED CACHE")
	if len(offline.Hits) != 1 || offline.Hits[0].ID != "claim-cache" || offline.Hits[0].Source != f.revisions["offline"].sha+":.design/claim-cache.json" || offline.Hits[0].Blob == "" {
		t.Fatal(offline)
	}
	if len(search("hosted", "subsystem-platform", "all", "provisioned cache").Hits) != 0 {
		t.Fatal("competing branch leaked")
	}
	if len(search("offline", "claim-delivery", "all", "provisioned cache").Hits) != 0 {
		t.Fatal("unreachable sibling leaked")
	}
	// The same source can both support and challenge a claim. Keep the supported route.
	mixed := search("base", "claim-delivery", "omit-challenges", "claim-delivery")
	if len(mixed.Hits) != 1 || len(mixed.Hits[0].Links) != 1 || mixed.Hits[0].Links[0].Type != "supported_by" {
		t.Fatal(mixed)
	}
	claim := f.revisions["base"].records["claim-delivery"]
	c := *claim.Claim
	c.Citations = c.Citations[1:]
	claim.Claim = &c
	fixtureGit(t, "switch", "-c", "challenge-only", "base")
	data, err := encode(claim)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(".design/claim-delivery.json", data, 0600); err != nil {
		t.Fatal(err)
	}
	fixtureGit(t, "add", ".design")
	fixtureGit(t, "commit", "-qm", "retain only contrary evidence")
	if len(search("HEAD", "subsystem-platform", "omit-challenges", "source-manual").Hits) != 0 {
		t.Fatal("challenge-only source entered the candidate set")
	}
	if len(search("HEAD", "subsystem-platform", "all", "source-manual").Hits) != 1 {
		t.Fatal("lost challenged source")
	}
	for _, args := range [][]string{{"revision", "offline", "subsystem-missing", "all", "cache"}, {"revision", "offline", "claim-cache", "invalid", "cache"}, {"revision", "offline", "claim-cache", "all", " "}, {"approved", "offline", "claim-cache", "all", "cache"}} {
		if out, err := runRetrieve(args); err == nil || len(out) > 0 {
			t.Fatalf("accepted invalid query %v", args)
		}
	}
}
