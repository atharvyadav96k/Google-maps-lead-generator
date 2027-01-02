package services

import (
	"google-maps-lead-generator/dtos"
	"slices"
	"testing"
)

func TestCleanLeads(t *testing.T) {
	leads := CleanLeads([]dtos.Place{
		{Name: "both", Phone: "+1 518-465-4771", Website: "https://www.acme.com/?utm_source=google&id=7",
			FoundEmails: []string{"acme@gmail.com", "user@domain.com", "Info@Acme.com", "acme@gmail.com"}},
		{Name: "fake email only", FoundEmails: []string{"user@domain.com", "logo@2x.png",
			"e7d54b729aaf49ea8b2f80dae22860aa@sentry.zipify.com"}},
		{Name: "email only", FoundEmails: []string{"%20hello@shop.in"}},
		{Name: "nothing"},
	}, "United States")

	var names []string
	for _, l := range leads {
		names = append(names, l.Name)
	}
	if !slices.Equal(names, []string{"both", "email only"}) {
		t.Fatalf("kept %v", names)
	}
	both := leads[0]
	if both.Phone != "+15184654771" || both.Website != "https://www.acme.com/?id=7" ||
		both.Email != "info@acme.com" || !slices.Equal(both.OtherEmails, []string{"acme@gmail.com"}) {
		t.Errorf("not cleaned: %+v", both)
	}
	if leads[1].Email != "hello@shop.in" {
		t.Errorf("email = %q", leads[1].Email)
	}
}

func TestCleanPhone(t *testing.T) {
	for _, tt := range []struct{ phone, code, want string }{
		{"084110 10849", "+91", "+918411010849"},
		{"+91 84110 10849", "+91", "+918411010849"},
		{"1800 123 4567", "+91", "18001234567"},
		{"(518) 465-4771", "+1", "+15184654771"},
		{"", "+1", ""},
	} {
		if got := cleanPhone(tt.phone, tt.code); got != tt.want {
			t.Errorf("cleanPhone(%q, %q) = %q, want %q", tt.phone, tt.code, got, tt.want)
		}
	}
}
