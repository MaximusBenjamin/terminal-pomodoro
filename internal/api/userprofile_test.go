package api

import "testing"

func TestProfileTextLosesControlCharacters(t *testing.T) {
	p := UserProfile{DisplayName: "Ev\x1b[31mil", StudyingSubject: "a\x07b",
		Subjects: []ProfileSubject{{Name: "x\x1b]0;pwned\x07y", Color: "#fff\n"}},
		Recent:   []ProfileSession{{Subject: "s\x1bt"}}}
	p.sanitize()
	if p.DisplayName != "Ev[31mil" || p.StudyingSubject != "ab" || p.Subjects[0].Name != "x]0;pwnedy" ||
		p.Subjects[0].Color != "#fff" || p.Recent[0].Subject != "st" {
		t.Errorf("not cleaned: %+v", p)
	}
}
