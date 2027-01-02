package jackett

import (
	"encoding/xml"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// torznabAPIError is an API-level failure document returned with HTTP 200.
// It is returned unwrapped so callers see the same message as before the
// streaming parser was introduced.
type torznabAPIError struct {
	msg string
}

func (e *torznabAPIError) Error() string { return e.msg }

// parseTorznabSearchBody decodes a search response while enforcing limit.
// Errors keep the prefixes callers and logs have always used for read and XML
// failures, while API-level error documents pass through unwrapped.
func parseTorznabSearchBody(r io.Reader, limit int64) (rss, error) {
	cr := &countReader{r: io.LimitReader(r, limit+1)}
	out, err := decodeTorznab(cr)
	if err != nil {
		if cr.n > limit {
			return rss{}, fmt.Errorf("jackett read: response body exceeds %d bytes", limit)
		}
		if apiErr, ok := err.(*torznabAPIError); ok {
			return rss{}, apiErr
		}
		if cr.err != nil {
			return rss{}, fmt.Errorf("jackett read: %w", cr.err)
		}
		return rss{}, fmt.Errorf("jackett xml: %w", err)
	}
	// Drain anything the parser did not read so an oversized trailing payload
	// is still rejected; the LimitReader caps this at limit+1.
	if _, err := io.Copy(io.Discard, cr); err != nil {
		if cr.n > limit {
			return rss{}, fmt.Errorf("jackett read: response body exceeds %d bytes", limit)
		}
		return rss{}, fmt.Errorf("jackett read: %w", err)
	}
	if cr.n > limit {
		return rss{}, fmt.Errorf("jackett read: response body exceeds %d bytes", limit)
	}
	return out, nil
}

func torznabErrorFor(code int, description string) error {
	desc := strings.TrimSpace(description)
	if desc == "" {
		desc = "unknown error"
	}
	if code == 100 || strings.Contains(strings.ToLower(desc), "api key") {
		return &torznabAPIError{msg: fmt.Sprintf("API Key 无效：%s", desc)}
	}
	return &torznabAPIError{msg: fmt.Sprintf("Jackett 返回错误 (code %d)：%s", code, desc)}
}

// countReader records how many bytes the decoder consumed and remembers the
// first non-EOF read error, so a transport error can be distinguished from
// malformed XML.
type countReader struct {
	r   io.Reader
	n   int64
	err error
}

func (c *countReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	if err != nil && err != io.EOF {
		c.err = err
	}
	return n, err
}

func xmlAttr(se xml.StartElement, local string) string {
	for _, a := range se.Attr {
		if a.Name.Local == local {
			return a.Value
		}
	}
	return ""
}

// decodeTorznab reads a Torznab RSS feed directly from r using raw tokens.
//
// encoding/xml's reflective Unmarshal spends most of its time resolving
// namespaces and reflecting over every element and attribute; a search fans
// out to many indexers and can return thousands of items. This parser keeps the
// same fields (including last-value-wins for repeated elements and the seeders
// /peers fallbacks) while skipping unused elements without building a
// reflection plan. RawToken still decodes entities and character data.
func decodeTorznab(r io.Reader) (rss, error) {
	dec := xml.NewDecoder(r)
	for {
		tok, err := dec.RawToken()
		if err == io.EOF {
			return rss{}, io.EOF
		}
		if err != nil {
			return rss{}, err
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		switch se.Name.Local {
		case "error":
			code, err := strconv.Atoi(strings.TrimSpace(xmlAttr(se, "code")))
			if err != nil {
				return rss{}, &torznabAPIError{msg: "jackett 返回错误响应"}
			}
			return rss{}, torznabErrorFor(code, xmlAttr(se, "description"))
		case "rss":
			return decodeTorznabRSS(dec)
		default:
			return rss{}, fmt.Errorf("expected element type <rss> but have <%s>", se.Name.Local)
		}
	}
}

func decodeTorznabRSS(dec *xml.Decoder) (rss, error) {
	var out rss
	seenChannel := false
	for {
		tok, err := dec.RawToken()
		if err != nil {
			return out, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Local == "channel" && !seenChannel {
				if err := decodeTorznabChannel(dec, &out.Channel); err != nil {
					return out, err
				}
				seenChannel = true
				continue
			}
			if err := skipRawElement(dec, 1); err != nil {
				return out, err
			}
		case xml.EndElement:
			if t.Name.Local == "rss" {
				return out, nil
			}
		}
	}
}

func decodeTorznabChannel(dec *xml.Decoder, ch *channel) error {
	for {
		tok, err := dec.RawToken()
		if err != nil {
			return err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Local == "item" {
				it, err := decodeTorznabItem(dec)
				if err != nil {
					return err
				}
				ch.Items = append(ch.Items, it)
				continue
			}
			if err := skipRawElement(dec, 1); err != nil {
				return err
			}
		case xml.EndElement:
			if t.Name.Local == "channel" {
				return nil
			}
			if t.Name.Local == "rss" {
				return fmt.Errorf("unexpected </rss> inside <channel>")
			}
		}
	}
}

func decodeTorznabItem(dec *xml.Decoder) (item, error) {
	var it item
	for {
		tok, err := dec.RawToken()
		if err != nil {
			return it, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "title":
				it.Title, err = readRawText(dec)
			case "link":
				it.Link, err = readRawText(dec)
			case "comments":
				it.Comments, err = readRawText(dec)
			case "guid":
				it.GUID, err = readRawText(dec)
			case "magnetURI":
				it.MagnetURI, err = readRawText(dec)
			case "size":
				it.Size, err = readRawText(dec)
			case "seeders":
				it.Seeders, err = readRawText(dec)
			case "peers":
				it.Peers, err = readRawText(dec)
			case "category":
				it.Category, err = readRawText(dec)
			case "pubDate":
				it.PubDate, err = readRawText(dec)
			case "jackettindexer":
				it.Tracker.ID = xmlAttr(t, "id")
				it.Tracker.Name, err = readRawText(dec)
			case "enclosure":
				it.Enclosure.URL = xmlAttr(t, "url")
				it.Enclosure.Type = xmlAttr(t, "type")
				err = skipRawElement(dec, 1)
			case "attr":
				// Torznab attributes are normally namespace-prefixed
				// (<torznab:attr>). RawToken leaves the prefix in Space; the
				// local name plus name/value attributes identify them without
				// resolving the namespace for every token.
				it.TorznabAttrs = append(it.TorznabAttrs, torznabAttr{
					Name:  xmlAttr(t, "name"),
					Value: xmlAttr(t, "value"),
				})
				err = skipRawElement(dec, 1)
			default:
				err = skipRawElement(dec, 1)
			}
			if err != nil {
				return it, err
			}
		case xml.EndElement:
			if t.Name.Local == "item" {
				return it, nil
			}
		}
	}
}

// readRawText consumes the current element through its matching end tag,
// collecting direct character data. Nested markup is skipped rather than
// leaking its text into a scalar field.
func readRawText(dec *xml.Decoder) (string, error) {
	// Most fields arrive as a single CharData token. Convert that once and only
	// allocate a growable buffer when CDATA or an entity split the text into
	// multiple chunks (the old code always copied into []byte and then copied
	// again into string).
	var buf []byte
	var single string
	seen := false
	depth := 1
	for {
		tok, err := dec.RawToken()
		if err != nil {
			return "", err
		}
		switch t := tok.(type) {
		case xml.CharData:
			if depth == 1 {
				if !seen {
					single = string(t)
					seen = true
					continue
				}
				if buf == nil {
					buf = make([]byte, 0, len(single)+len(t))
					buf = append(buf, single...)
					single = ""
				}
				buf = append(buf, t...)
			}
		case xml.StartElement:
			depth++
		case xml.EndElement:
			depth--
			if depth == 0 {
				if buf != nil {
					return string(buf), nil
				}
				return single, nil
			}
		}
	}
}

func skipRawElement(dec *xml.Decoder, depth int) error {
	for depth > 0 {
		tok, err := dec.RawToken()
		if err != nil {
			return err
		}
		switch tok.(type) {
		case xml.StartElement:
			depth++
		case xml.EndElement:
			depth--
		}
	}
	return nil
}
