package backend

import (
	"strings"
	"testing"
	"time"
)

func TestBuildVKCookieHeaderFiltersDomains(t *testing.T) {
	header := buildVKCookieHeader([]cdpCookie{
		{Name: "remixsid", Value: "abcdef1234567890", Domain: ".vk.ru"},
		{Name: "p", Value: "user-token", Domain: "vk.ru"},
		{Name: "foreign", Value: "nope", Domain: ".example.com"},
		{Name: "myteam", Value: "nope", Domain: "calls.myteam.mail.ru"},
	})
	for _, want := range []string{"remixsid=abcdef1234567890", "p=user-token"} {
		if !strings.Contains(header, want) {
			t.Fatalf("header %q does not contain %q", header, want)
		}
	}
	for _, unwanted := range []string{"foreign=", "myteam="} {
		if strings.Contains(header, unwanted) {
			t.Fatalf("header %q contains %q", header, unwanted)
		}
	}
}

func TestBuildVKCookieHeaderPrefersHostSpecificCookie(t *testing.T) {
	header := buildVKCookieHeader([]cdpCookie{
		{Name: "remixsid", Value: "generic", Domain: ".vk.ru"},
		{Name: "remixsid", Value: "specific", Domain: "login.vk.ru"},
	})
	if header != "remixsid=specific" {
		t.Fatalf("header = %q, want host-specific value", header)
	}
}

func TestBuildVKCookieHeaderSkipsExpiredAndDeleted(t *testing.T) {
	expired := float64(time.Now().Add(-time.Hour).Unix())
	header := buildVKCookieHeader([]cdpCookie{
		{Name: "old", Value: "x", Domain: "vk.ru", Expires: expired},
		{Name: "gone", Value: "DELETED", Domain: "vk.ru"},
		{Name: "keep", Value: "1", Domain: "vk.ru"},
	})
	if header != "keep=1" {
		t.Fatalf("header = %q", header)
	}
}

func TestBuildVKCookieHeaderAuthorizesSession(t *testing.T) {
	header := buildVKCookieHeader([]cdpCookie{
		{Name: "remixsid", Value: "0123456789abcdef", Domain: ".vk.com"},
	})
	if !hasAuthorizedVKCookie(header) {
		t.Fatalf("header %q should be accepted as authorized", header)
	}
	if hasAuthorizedVKCookie("p=1") {
		t.Fatal("header without remixsid must not be authorized")
	}
}
