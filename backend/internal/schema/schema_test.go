package schema

import "testing"

func TestCompareDetectsBreakingAndNonBreaking(t *testing.T) {
	base, err := ParseJSON([]byte(`{
		"id": "usr_1",
		"amount": 100,
		"status": "active",
		"tags": ["pro"],
		"meta": {"region": "us-east-1"}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	curr, err := ParseJSON([]byte(`{
		"id": "usr_1",
		"amount": "100",
		"tags": [123],
		"meta": {"region": null, "tier": "gold"},
		"created_at": "2026-12-31T00:00:00Z"
	}`))
	if err != nil {
		t.Fatal(err)
	}

	rep := Compare(base, curr)
	if !rep.HasBreaking {
		t.Fatalf("expected breaking changes, got %+v", rep)
	}
	if rep.BreakingCount != 4 {
		t.Fatalf("expected 4 breaking changes (status removed, amount type, tags[], meta.region null), got %d: %+v", rep.BreakingCount, rep.Changes)
	}
	if rep.NonBreakingCount != 2 {
		t.Fatalf("expected 2 non-breaking changes (created_at, meta.tier), got %d: %+v", rep.NonBreakingCount, rep.Changes)
	}

	doc := InferJSONSchema(base)
	if doc["$schema"] != "https://json-schema.org/draft/2020-12/schema" || doc["type"] != "object" {
		t.Fatalf("unexpected schema output: %+v", doc)
	}
}
