package services

import (
	"net/url"
	"slices"
	"strings"
)

const (
	NoWebsite  = "No website"
	SocialPage = "Social page only"
	SharedPage = "Free or shared page"
	OwnWebsite = "Own website"
)

var socialSites = []string{"instagram.com", "facebook.com", "fb.com", "fb.me", "fb.watch", "m.me", "messenger.com",
	"tiktok.com", "twitter.com", "x.com", "youtube.com", "youtu.be", "linkedin.com", "pinterest.com", "pinterest.co.uk",
	"threads.net", "threads.com", "snapchat.com", "whatsapp.com", "wa.me", "t.me", "telegram.me",
	"nextdoor.com", "nextdoor.co.uk"}

// Pages on somebody else's domain: link lists, free website makers, ordering, booking and directories.
var sharedSites = []string{
	"linktr.ee", "beacons.ai", "linkin.bio", "bio.link", "lnk.bio", "taplink.cc", "campsite.bio", "carrd.co",
	"msha.ke", "flow.page", "solo.to", "about.me",
	"business.site", "sites.google.com", "maps.google.com", "docs.google.com", "google.com", "g.page", "goo.gl",
	"wixsite.com", "weebly.com", "wordpress.com", "blogspot.com", "blogspot.co.uk", "webnode.com", "webnode.co.uk",
	"webnode.page", "godaddysites.com", "square.site", "myshopify.com", "squarespace.com", "jimdosite.com",
	"jimdofree.com", "yolasite.com", "ueniweb.com", "webflow.io", "strikingly.com", "mystrikingly.com",
	"github.io", "netlify.app", "vercel.app", "webador.co.uk", "webador.com",
	"just-eat.co.uk", "deliveroo.co.uk", "ubereats.com", "foodhub.co.uk", "foodhub.com", "doordash.com", "grubhub.com",
	"toasttab.com", "orderdigital.co.uk", "whatthefork.app", "urapppro.com", "placesong.top", "opentable.com", "opentable.co.uk", "tripadvisor.com", "tripadvisor.co.uk", "tripadvisor.in",
	"zomato.com", "swiggy.com", "magicpin.in",
	"booksy.com", "fresha.com", "treatwell.co.uk", "setmore.com", "calendly.com", "vagaro.com", "styleseat.com",
	"yell.com", "yelp.com", "yelp.co.uk", "checkatrade.com", "trustpilot.com", "bark.com", "freeindex.co.uk",
	"justdial.com", "indiamart.com",
}

// LeadType reads only the link; the website is never opened.
func LeadType(website string) string {
	website = strings.TrimSpace(website)
	if website == "" {
		return NoWebsite
	}
	if !strings.Contains(website, "://") {
		website = "https://" + website
	}
	site, err := url.Parse(website)
	if err != nil || site.Hostname() == "" {
		return OwnWebsite
	}
	host := strings.ToLower(strings.TrimSuffix(site.Hostname(), "."))
	on := func(domain string) bool { return host == domain || strings.HasSuffix(host, "."+domain) }
	switch {
	case slices.ContainsFunc(socialSites, on):
		return SocialPage
	case slices.ContainsFunc(sharedSites, on):
		return SharedPage
	}
	return OwnWebsite
}

// withoutRedirect turns Google's "/url?q=<website>" links into the website itself.
func withoutRedirect(website string) string {
	link, err := url.Parse(website)
	if err != nil || link.Path != "/url" || (link.Host != "" && !strings.HasSuffix(link.Hostname(), "google.com")) {
		return website
	}
	if target := link.Query().Get("q"); target != "" {
		return target
	}
	return website
}
