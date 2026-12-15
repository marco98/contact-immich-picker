package main

import (
	"bytes"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"image"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"unicode/utf8"
)

type CardDAV struct {
	URL  string
	User string
	Pass string
}

type Contact struct {
	Href     string
	ETag     string
	Data     string
	Name     string
	HasPhoto bool
	Photo    image.Image
}

const addressbookQuery = `<?xml version="1.0" encoding="utf-8"?>
<C:addressbook-query xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav">
  <D:prop><D:getetag/><C:address-data/></D:prop>
</C:addressbook-query>`

func (c *CardDAV) request(method, target, body string, hdr map[string]string) (*http.Response, error) {
	req, err := http.NewRequest(method, target, strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(c.User, c.Pass)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := httpc.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		return nil, fmt.Errorf("carddav %s: %s: %s", method, resp.Status, strings.TrimSpace(string(msg)))
	}
	return resp, nil
}

func (c *CardDAV) List() ([]Contact, error) {
	resp, err := c.request("REPORT", c.URL, addressbookQuery, map[string]string{"Depth": "1", "Content-Type": "application/xml"})
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	var ms struct {
		Responses []struct {
			Href string `xml:"href"`
			ETag string `xml:"propstat>prop>getetag"`
			Data string `xml:"propstat>prop>address-data"`
		} `xml:"response"`
	}
	if err := xml.NewDecoder(resp.Body).Decode(&ms); err != nil {
		return nil, err
	}

	base, err := url.Parse(c.URL)
	if err != nil {
		return nil, err
	}
	var cs []Contact
	for _, r := range ms.Responses {
		if r.Data == "" {
			continue
		}
		href, err := base.Parse(r.Href)
		if err != nil {
			continue
		}
		name, hasPhoto := parseVCard(r.Data)
		if name == "" {
			name = href.Path
		}
		cs = append(cs, Contact{Href: href.String(), ETag: r.ETag, Data: r.Data, Name: name, HasPhoto: hasPhoto, Photo: decodePhoto(r.Data)})
	}
	sort.Slice(cs, func(i, j int) bool { return strings.ToLower(cs[i].Name) < strings.ToLower(cs[j].Name) })
	return cs, nil
}

func (c *CardDAV) SetPhoto(ct Contact, jpg []byte) error {
	resp, err := c.request("PUT", ct.Href, setPhoto(ct.Data, jpg), map[string]string{
		"Content-Type": "text/vcard; charset=utf-8",
		"If-Match":     ct.ETag,
	})
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	return nil
}

func unfold(data string) []string {
	data = strings.NewReplacer("\r\n ", "", "\r\n\t", "", "\n ", "", "\n\t", "").Replace(data)
	var out []string
	for _, l := range strings.Split(data, "\n") {
		if l = strings.TrimRight(l, "\r"); l != "" {
			out = append(out, l)
		}
	}
	return out
}

// Folds at 75 octets without splitting a UTF-8 rune.
func fold(line string) string {
	var b strings.Builder
	n := 0
	for _, r := range line {
		rl := utf8.RuneLen(r)
		if n+rl > 75 {
			b.WriteString("\r\n ")
			n = 1
		}
		b.WriteRune(r)
		n += rl
	}
	return b.String()
}

// parseVCard returns "Firstname Lastname" (from N, falling back to FN) and whether a PHOTO exists.
func parseVCard(data string) (name string, hasPhoto bool) {
	var fn, n string
	for _, l := range unfold(data) {
		key, val, _ := strings.Cut(l, ":")
		prop, _, _ := strings.Cut(key, ";")
		switch strings.ToUpper(prop) {
		case "FN":
			fn = val
		case "N":
			n = val
		case "PHOTO":
			hasPhoto = true
		}
	}
	if parts := strings.Split(n, ";"); len(parts) >= 2 {
		name = strings.TrimSpace(parts[1] + " " + parts[0])
	}
	if name == "" {
		name = fn
	}
	return name, hasPhoto
}

// decodePhoto returns the embedded PHOTO image, or nil if there is none or it is a URL.
func decodePhoto(data string) image.Image {
	for _, l := range unfold(data) {
		key, val, _ := strings.Cut(l, ":")
		prop, _, _ := strings.Cut(key, ";")
		if !strings.EqualFold(prop, "PHOTO") {
			continue
		}
		b64 := val
		if _, after, ok := strings.Cut(val, "base64,"); ok {
			b64 = after
		} else if !strings.Contains(strings.ToUpper(key), "ENCODING=B") {
			return nil
		}
		b, err := base64.StdEncoding.DecodeString(b64)
		if err != nil {
			return nil
		}
		img, _, err := image.Decode(bytes.NewReader(b))
		if err != nil {
			return nil
		}
		return img
	}
	return nil
}

func setPhoto(data string, jpg []byte) string {
	b64 := base64.StdEncoding.EncodeToString(jpg)
	lines := unfold(data)
	photo := "PHOTO;ENCODING=b;TYPE=JPEG:" + b64
	for _, l := range lines {
		if strings.HasPrefix(l, "VERSION:4") {
			photo = "PHOTO:data:image/jpeg;base64," + b64
		}
	}
	var out []string
	for _, l := range lines {
		up := strings.ToUpper(l)
		if strings.HasPrefix(up, "PHOTO:") || strings.HasPrefix(up, "PHOTO;") {
			continue
		}
		if up == "END:VCARD" {
			out = append(out, photo)
		}
		out = append(out, fold(l))
	}
	return strings.Join(out, "\r\n") + "\r\n"
}
