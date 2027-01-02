package services

import (
	"google-maps-lead-generator/dtos"
	"testing"
)

func TestLeadType(t *testing.T) {
	for website, want := range map[string]string{
		"":                                     NoWebsite,
		"https://www.instagram.com/joescafe/":  SocialPage,
		"http://m.facebook.com/joescafe":       SocialPage,
		"facebook.com/joescafe":                SocialPage,
		"https://linktr.ee/joescafe":           SharedPage,
		"https://joescafe.wixsite.com/home":    SharedPage,
		"https://sites.google.com/view/joes":   SharedPage,
		"https://www.just-eat.co.uk/joes/menu": SharedPage,
		"https://www.joescafe.co.uk/":          OwnWebsite,
		"https://www.netflix.com/":             OwnWebsite, // ends in "x.com"
		"https://instagram.com.joescafe.co.uk": OwnWebsite,
		"https://joes.co.uk/?ref=facebook.com": OwnWebsite,
	} {
		if got := LeadType(website); got != want {
			t.Errorf("LeadType(%q) = %q, want %q", website, got, want)
		}
	}
}

func TestCleanLeadsSetsLeadType(t *testing.T) {
	leads := CleanLeads([]dtos.Place{{Phone: "1", Website: "/url?q=https://www.instagram.com/joes%3Futm_source%3Dmaps&opi=1"}}, "")
	if len(leads) != 1 || leads[0].LeadType != SocialPage || leads[0].Website != "https://www.instagram.com/joes" {
		t.Errorf("got %+v", leads)
	}
}
