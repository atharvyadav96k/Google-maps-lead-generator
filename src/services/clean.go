package services

import (
	"google-maps-lead-generator/dtos"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

var (
	emailPattern = regexp.MustCompile(`^[a-z0-9._%+\-]+@[a-z0-9\-]+(\.[a-z0-9\-]+)*\.[a-z]{2,}$`)
	hexName      = regexp.MustCompile(`^[0-9a-f]{24,}$`)
	notDigit     = regexp.MustCompile(`\D`)
)

// Text that website templates and error trackers leave behind instead of a real address.
var (
	fakeDomains = []string{"domain.com", "yourdomain.com", "example.com", "example.org", "example.net",
		"mystore.com", "yoursite.com", "website.com", "company.com"}
	fakeEmails   = []string{"domain@mail.com", "email@mail.com", "name@mail.com", "user@mail.com"}
	fakeEndings  = []string{".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg", ".js", ".css"}
	trackerNames = []string{"sentry", "wixpress"}
)

// Google leaves out the country code when searching from inside the same country.
var callingCodes = map[string]string{"India": "+91", "United States": "+1"}

// CleanLeads tidies each place and keeps only those with a phone number or a real email.
func CleanLeads(places []dtos.Place, country string) []dtos.Place {
	leads := make([]dtos.Place, 0, len(places))
	for _, p := range places {
		p.Phone = cleanPhone(p.Phone, callingCodes[country])
		p.Website = withoutTracking(withoutRedirect(p.Website))
		p.LeadType = LeadType(p.Website)
		p.Email, p.OtherEmails = pickEmails(p.FoundEmails, p.Website)
		if p.Phone != "" || p.Email != "" {
			leads = append(leads, p)
		}
	}
	return leads
}

func cleanPhone(phone, callingCode string) string {
	digits := notDigit.ReplaceAllString(phone, "")
	switch {
	case digits == "":
		return ""
	case strings.HasPrefix(strings.TrimSpace(phone), "+"):
		return "+" + digits
	case callingCode == "+91" && len(digits) == 11 && digits[0] == '0',
		callingCode == "+1" && len(digits) == 10:
		return callingCode + strings.TrimPrefix(digits, "0")
	}
	return digits
}

// pickEmails returns the best email first: one on the business's own website domain if there is one.
func pickEmails(found []string, website string) (string, []string) {
	var emails []string
	for _, email := range found {
		if decoded, err := url.PathUnescape(email); err == nil {
			email = decoded
		}
		email = strings.ToLower(strings.Trim(email, " .\t\n"))
		if isRealEmail(email) && !slices.Contains(emails, email) {
			emails = append(emails, email)
		}
	}
	if len(emails) == 0 {
		return "", nil
	}
	if site, err := url.Parse(website); err == nil && site.Hostname() != "" {
		domain := strings.TrimPrefix(strings.ToLower(site.Hostname()), "www.")
		if i := slices.IndexFunc(emails, func(e string) bool { return strings.HasSuffix(e, "@"+domain) }); i > 0 {
			best := emails[i]
			emails = slices.Insert(slices.Delete(emails, i, i+1), 0, best)
		}
	}
	return emails[0], emails[1:]
}

func isRealEmail(email string) bool {
	if !emailPattern.MatchString(email) || slices.Contains(fakeEmails, email) {
		return false
	}
	name, domain, _ := strings.Cut(email, "@")
	return !hexName.MatchString(name) &&
		!slices.Contains(fakeDomains, domain) &&
		!slices.ContainsFunc(fakeEndings, func(end string) bool { return strings.HasSuffix(domain, end) }) &&
		!slices.ContainsFunc(trackerNames, func(t string) bool { return strings.Contains(domain, t) })
}

func withoutTracking(website string) string {
	site, err := url.Parse(website)
	if err != nil || site.RawQuery == "" {
		return website
	}
	query := site.Query()
	for key := range query {
		if strings.HasPrefix(key, "utm_") || key == "gclid" || key == "fbclid" || key == "y_source" {
			query.Del(key)
		}
	}
	site.RawQuery = query.Encode()
	return site.String()
}
