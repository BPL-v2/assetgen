package items

import "testing"

func TestEncodeName(t *testing.T) {
	if got := encodeName(`Atziri's "Promise": 10%, red`); got != "Atziris_Promise_10_red" {
		t.Errorf("encodeName = %q", got)
	}
}

func TestPyQuote(t *testing.T) {
	if got := pyQuote("Art/2DItems/Rings/Ring 1~ö"); got != "Art/2DItems/Rings/Ring%201~%C3%B6" {
		t.Errorf("pyQuote = %q", got)
	}
}

func TestPlanCollisions(t *testing.T) {
	g := games[0]
	mk := func(name, dds, domain string) item {
		it := item{Name: name, Domain: domain}
		it.VisualIdentity.DDSFile = dds
		return it
	}
	plan := map[string]job{}
	// The first item with a name wins, for plain and generated icons alike.
	planItem(plan, mk("Ring", "Art/a.dds", ""), g, "poe1/items/uniques", nil)
	planItem(plan, mk("Ring", "Art/b.dds", ""), g, "poe1/items/uniques", nil)
	planItem(plan, mk("Flask", "Art/f1.dds", "flask"), g, "poe1/items/uniques", nil)
	planItem(plan, mk("Flask", "Art/f2.dds", "flask"), g, "poe1/items/uniques", nil)
	if j := plan["poe1/items/uniques/Ring.webp"]; j.url != g.base+"Art/a.webp" || j.kind != "copy" {
		t.Errorf("Ring = %+v", j)
	}
	if j := plan["poe1/items/uniques/Flask.webp"]; j.url != g.base+"Art/f1.webp" || j.kind != "flask" {
		t.Errorf("Flask = %+v", j)
	}

	// Gem bases produce one icon per variant; "of Trarthus" variants get sparkles.
	gems := map[string][]gemVariant{"Fireball": {
		{displayName: "Fireball", color: "b"},
		{displayName: "Fireball of Trarthus", color: "b"},
	}}
	gemItem := mk("Fireball", "Art/fb.dds", "misc")
	gemItem.ItemClass = "Active Skill Gem"
	planItem(plan, gemItem, g, "poe1/items/basetypes", gems)
	// A weapon with the gem's name doesn't replace the gem icon.
	sword := mk("Fireball", "Art/sword.dds", "weapon")
	sword.ItemClass = "One Hand Sword"
	planItem(plan, sword, g, "poe1/items/basetypes", gems)
	if j := plan["poe1/items/basetypes/Fireball.webp"]; j.kind != "gem" || j.url != g.base+"Art/fb.webp" {
		t.Errorf("Fireball = %+v", j)
	}
	if j := plan["poe1/items/basetypes/Fireball_of_Trarthus.webp"]; j.kind != "gem" || j.disc != "alt_z" {
		t.Errorf("Trarthus = %+v", j)
	}
}
