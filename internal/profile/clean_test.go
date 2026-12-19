package profile

import (
	"slices"
	"strings"
	"testing"

	"github.com/mehtahetul/proximate/internal/models"
)

func valid() models.Profile {
	return models.Profile{Name: "Asha Rao", Headline: "M.Tech student", CompanyName: "IIIT Bangalore"}
}

func TestCleanFields(t *testing.T) {
	tests := []struct {
		name string
		edit func(*models.Profile)
		ok   bool
	}{
		{"only required fields", func(p *models.Profile) {}, true},
		{"100 Hindi letters", func(p *models.Profile) { p.Name = strings.Repeat("आ", 100) }, true},
		{"name of spaces", func(p *models.Profile) { p.Name = "   " }, false},
		{"name too long", func(p *models.Profile) { p.Name = strings.Repeat("a", 101) }, false},
		{"no company", func(p *models.Profile) { p.CompanyName = "" }, false},
		{"bio too long", func(p *models.Profile) { p.Bio = strings.Repeat("a", 501) }, false},
		{"skill too long", func(p *models.Profile) { p.Skills = []string{strings.Repeat("a", 31)} }, false},
		{"11 skills", func(p *models.Profile) { p.Skills = strings.Split("a,b,c,d,e,f,g,h,i,j,k", ",") }, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := valid()
			tt.edit(&p)
			if err := Clean(&p); (err == nil) != tt.ok {
				t.Errorf("got error %v, want ok = %v", err, tt.ok)
			}
		})
	}
}

func TestCleanTidies(t *testing.T) {
	p := valid()
	p.Name = "  Asha Rao "
	p.Skills = []string{" go ", "", "go", "sql"}
	if err := Clean(&p); err != nil {
		t.Fatal(err)
	}
	if p.Name != "Asha Rao" || !slices.Equal(p.Skills, []string{"go", "sql"}) {
		t.Errorf("got name %q, skills %q", p.Name, p.Skills)
	}
}

func TestCleanLinkedIn(t *testing.T) {
	tests := []struct{ in, want string }{ // want "" means rejected
		{"https://www.linkedin.com/in/asha", "https://www.linkedin.com/in/asha"},
		{"http://in.linkedin.com/in/asha", "https://in.linkedin.com/in/asha"},
		{" linkedin.com/in/asha ", "https://linkedin.com/in/asha"},
		{"javascript:alert(1)", ""},
		{"javascript://linkedin.com/%0aalert(1)", ""},
		{"https://linkedin.com.evil.com/in/asha", ""},
		{"https://linkedin.com@evil.com/in/asha", ""},
		{"https://evillinkedin.com/in/asha", ""},
	}
	for _, tt := range tests {
		got, err := cleanLinkedIn(tt.in)
		if got != tt.want || (err == nil) != (tt.want != "") {
			t.Errorf("cleanLinkedIn(%q) = %q, %v; want %q", tt.in, got, err, tt.want)
		}
	}
}
