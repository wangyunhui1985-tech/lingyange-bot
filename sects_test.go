package main

import "testing"

func TestSectNameLookup(t *testing.T) {
	want := []string{
		"长孙无忌", "杜如晦", "魏征", "房玄龄", "高士廉", "萧瑀",
		"虞世南", "刘政会", "唐俭", "张公谨", "李靖", "李勣",
		"李孝恭", "尉迟敬德", "段志玄", "刘弘基", "屈突通", "殷开山",
		"柴绍", "长孙顺德", "张亮", "侯君集", "程知节", "秦琼",
	}
	if len(want) != sectCount {
		t.Fatalf("want %d names", sectCount)
	}
	for i, name := range want {
		got, err := SectName(i)
		if err != nil || got != name {
			t.Fatalf("sect %d = %q %v, want %q", i, got, err, name)
		}
		wantLabel := itoa(i) + " · " + name
		if SectLabel(i) != wantLabel {
			t.Fatalf("label %d = %q, want %q", i, SectLabel(i), wantLabel)
		}
	}
	if _, err := SectName(24); err == nil {
		t.Fatal("sect 24 should be rejected")
	}
	if SectOptionLabel(0) != "0 · 长孙无忌（赵国公）" {
		t.Fatalf("option 0 = %q", SectOptionLabel(0))
	}
	if SectOptionLabel(10) != "10 · 李靖（卫国公）" {
		t.Fatalf("option 10 = %q", SectOptionLabel(10))
	}
	if SectOptionLabel(23) != "23 · 秦琼（胡国公）" {
		t.Fatalf("option 23 = %q", SectOptionLabel(23))
	}
	if sectTitles[9] != "郯国公" || sectTitles[17] != "郧国公" || sectTitles[20] != "郧国公" {
		t.Fatalf("titles 9/17/20 = %s %s %s", sectTitles[9], sectTitles[17], sectTitles[20])
	}
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return string(rune('0'+n/10)) + string(rune('0'+n%10))
}

func TestSectPlanFixedRandomRoundRobin(t *testing.T) {
	hero := 10
	fixed, err := ParseSectPlan("", &hero, nil)
	if err != nil {
		t.Fatal(err)
	}
	if fixed.Mode != "fixed" {
		t.Fatalf("omitted mode = %s, want fixed", fixed.Mode)
	}
	for i := 0; i < 3; i++ {
		id, err := fixed.Next()
		if err != nil || id != 10 {
			t.Fatalf("fixed next = %d %v", id, err)
		}
	}

	sect := 23
	fromSect, err := ParseSectPlan("fixed", nil, &sect)
	if err != nil {
		t.Fatal(err)
	}
	id, err := fromSect.Next()
	if err != nil || id != 23 {
		t.Fatalf("sect alias = %d %v", id, err)
	}

	bad := 24
	if _, err := ParseSectPlan("fixed", &bad, nil); err == nil {
		t.Fatal("fixed hero 24 should fail")
	}
	if _, err := ParseSectPlan("shuffle", nil, nil); err == nil {
		t.Fatal("unknown mode should fail")
	}

	rr, err := ParseSectPlan("round_robin", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 26; i++ {
		id, err := rr.Next()
		if err != nil {
			t.Fatal(err)
		}
		if int(id) != i%sectCount {
			t.Fatalf("round robin step %d = %d", i, id)
		}
	}

	rnd, err := ParseSectPlan("random", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	seq := []int{0, 23, 7, 7, 12}
	rnd.randN = func(n int) (int, error) {
		if n != sectCount {
			t.Fatalf("random bound %d", n)
		}
		v := seq[0]
		seq = seq[1:]
		return v, nil
	}
	for _, want := range []uint8{0, 23, 7, 7, 12} {
		id, err := rnd.Next()
		if err != nil || id != want {
			t.Fatalf("random next = %d %v, want %d", id, err, want)
		}
	}

	live, err := ParseSectPlan("random", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[uint8]bool{}
	for i := 0; i < 80; i++ {
		id, err := live.Next()
		if err != nil {
			t.Fatal(err)
		}
		if id > 23 {
			t.Fatalf("random id %d out of range", id)
		}
		seen[id] = true
	}
	if len(seen) < 2 {
		t.Fatal("random allocation did not vary")
	}
}
