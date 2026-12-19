// Package profile holds the rules for what a profile may contain. Like the
// connection package it is pure: no database and no HTTP.
package profile

import (
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/lib/pq"
	"github.com/mehtahetul/proximate/internal/models"
)

const (
	maxSkills      = 10
	maxSkillLength = 30
)

var errLinkedIn = errors.New("LinkedIn link must look like https://www.linkedin.com/in/your-name")

// Clean tidies a profile in place, and returns an error the user can act on
// if something in it isn't allowed.
func Clean(p *models.Profile) error {
	fields := []struct {
		name     string
		value    *string
		max      int // characters; matches the column size where there is one
		required bool
	}{
		{"name", &p.Name, 100, true},
		{"headline", &p.Headline, 150, true},
		{"company or college", &p.CompanyName, 150, true},
		{"bio", &p.Bio, 500, false},
	}
	for _, f := range fields {
		*f.value = strings.TrimSpace(*f.value)
		if f.required && *f.value == "" {
			return fmt.Errorf("%s is required", f.name)
		}
		if utf8.RuneCountInString(*f.value) > f.max {
			return fmt.Errorf("%s is too long, use %d characters or fewer", f.name, f.max)
		}
	}

	skills := pq.StringArray{}
	for _, s := range p.Skills {
		s = strings.TrimSpace(s)
		if s == "" || slices.Contains(skills, s) {
			continue
		}
		if utf8.RuneCountInString(s) > maxSkillLength {
			return fmt.Errorf("each skill can be %d characters at most", maxSkillLength)
		}
		skills = append(skills, s)
	}
	if len(skills) > maxSkills {
		return fmt.Errorf("add %d skills at most", maxSkills)
	}
	p.Skills = skills

	link, err := cleanLinkedIn(p.LinkedInURL)
	p.LinkedInURL = link
	return err
}

// cleanLinkedIn accepts only https links to linkedin.com. Anything else
// could send people to a fake site, or run code ("javascript:...") when
// they click it.
func cleanLinkedIn(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw // people paste "linkedin.com/in/name"
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil {
		return "", errLinkedIn
	}
	host := strings.ToLower(u.Host)
	if host != "linkedin.com" && !strings.HasSuffix(host, ".linkedin.com") {
		return "", errLinkedIn
	}
	u.Scheme = "https"
	link := u.String()
	if len(link) > 255 {
		return "", errLinkedIn
	}
	return link, nil
}
