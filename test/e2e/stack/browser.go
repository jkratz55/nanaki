package stack

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"

	"golang.org/x/net/html"
)

// browser fills in the pages of the identity provider for a user.
type browser struct {
	client             *http.Client
	username, password string
}

func newBrowser(username, password string) (*browser, error) {
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, err
	}
	return &browser{client: &http.Client{Jar: jar}, username: username, password: password}, nil
}

// approve signs in on the page of a device login, and agrees to everything.
func (b *browser) approve(ctx context.Context, address string) error {
	const mostPages = 5
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, http.NoBody)
	if err != nil {
		return err
	}
	for range mostPages {
		page, location, err := b.open(request)
		if err != nil {
			return err
		}
		form := findForm(page)
		if form == nil {
			return nil // The last page only says that it is done.
		}
		target, err := location.Parse(form.action)
		if err != nil {
			return err
		}
		if form.fields.Has("username") {
			form.fields.Set("username", b.username)
			form.fields.Set("password", b.password)
		}
		form.fields.Del("cancel") // Of the two buttons, the one that agrees.
		request, err = http.NewRequestWithContext(ctx, http.MethodPost, target.String(), strings.NewReader(form.fields.Encode()))
		if err != nil {
			return err
		}
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	return errors.New("the identity provider keeps asking: are the user and the password right?")
}

func (b *browser) open(request *http.Request) (page *html.Node, location *url.URL, err error) {
	response, err := b.client.Do(request)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		text, _ := io.ReadAll(io.LimitReader(response.Body, 500))
		return nil, nil, fmt.Errorf("the identity provider answered %s: %s", response.Status, text)
	}
	page, err = html.Parse(response.Body)
	return page, response.Request.URL, err
}

// form is what a page asks for.
type form struct {
	action string
	fields url.Values
}

// findForm returns the first form of a page, or nil.
func findForm(page *html.Node) *form {
	for node := range page.Descendants() {
		if node.Type != html.ElementNode || node.Data != "form" {
			continue
		}
		found := &form{action: attribute(node, "action"), fields: url.Values{}}
		for field := range node.Descendants() {
			if name := attribute(field, "name"); field.Type == html.ElementNode && name != "" {
				found.fields.Set(name, attribute(field, "value"))
			}
		}
		return found
	}
	return nil
}

func attribute(node *html.Node, name string) string {
	for _, attribute := range node.Attr {
		if attribute.Key == name {
			return attribute.Val
		}
	}
	return ""
}
