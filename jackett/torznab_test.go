package jackett

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
	"testing"
)

const torznabFixture = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:torznab="http://torznab.com/schemas/2015/feed">
<channel>
<title>Example Feed</title>
<item>
<title>A &amp; B &#x4E2D; <![CDATA[<raw>]]></title>
<link>http://example.test/1</link>
<comments>http://example.test/comments/1</comments>
<guid isPermaLink="false">magnet:?xt=urn:btih:1111&amp;dn=one</guid>
<magnetURI>magnet:?xt=urn:btih:1111&amp;dn=one</magnetURI>
<size>1500000000</size>
<pubDate>Mon, 05 Jan 2026 10:00:00 +0800</pubDate>
<jackettindexer id="dmhy"> 动漫花园 </jackettindexer>
<category>5070</category>
<enclosure url="http://example.test/torrent/1.torrent" type="application/x-bittorrent" length="123"/>
<torznab:attr name="seeders" value="50"/>
<torznab:attr name="peers" value="5"/>
<torznab:attr name="category" value="200001"/>
<description><p>nested <b>ignored</b></p></description>
</item>
<item>
<title>Second</title>
<guid>magnet:?xt=urn:btih:2222</guid>
<link>http://example.test/2</link>
<seeders>7</seeders>
<peers>3</peers>
<comments/>
</item>
</channel>
</rss>`

// TestDecodeTorznabMatchesXMLUnmarshal pins the streaming parser to the
// encoding/xml result for the Torznab fields the search path consumes.
func TestDecodeTorznabMatchesXMLUnmarshal(t *testing.T) {
	var want rss
	if err := xml.Unmarshal([]byte(torznabFixture), &want); err != nil {
		t.Fatalf("reference xml.Unmarshal: %v", err)
	}
	got, err := decodeTorznab(strings.NewReader(torznabFixture))
	if err != nil {
		t.Fatalf("decodeTorznab: %v", err)
	}
	if !reflect.DeepEqual(got.Channel, want.Channel) {
		t.Fatalf("decoded channel differs:\n got: %#v\nwant: %#v", got.Channel, want.Channel)
	}
}

// TestDecodeTorznabRepeatedElements verifies repeated scalar elements keep
// the last value, as encoding/xml does for a non-slice struct field.
func TestDecodeTorznabRepeatedElements(t *testing.T) {
	const body = `<rss><channel><item><title>first</title><title>second</title><size>1</size><size>2</size></item></channel></rss>`
	var want rss
	if err := xml.Unmarshal([]byte(body), &want); err != nil {
		t.Fatalf("reference xml.Unmarshal: %v", err)
	}
	got, err := decodeTorznab(strings.NewReader(body))
	if err != nil {
		t.Fatalf("decodeTorznab: %v", err)
	}
	if !reflect.DeepEqual(got.Channel, want.Channel) {
		t.Fatalf("decoded channel differs:\n got: %#v\nwant: %#v", got.Channel, want.Channel)
	}
}

func TestParseTorznabSearchBodyErrors(t *testing.T) {
	cases := []struct {
		name    string
		body    string
		want    string
		wantPfx string
	}{
		{
			name: "api key rejected",
			body: `<?xml version="1.0"?><error code="100" description="Invalid API Key" />`,
			want: "API Key 无效：Invalid API Key",
		},
		{
			name: "other api error",
			body: `<error code="900" description="Something broke" />`,
			want: "Jackett 返回错误 (code 900)：Something broke",
		},
		{
			name: "bad error code",
			body: `<error code="not-a-number" description="x" />`,
			want: "jackett 返回错误响应",
		},
		{
			name: "wrong root",
			body: `<caps><server title="x"/></caps>`,
			want: "jackett xml: expected element type <rss> but have <caps>",
		},
		{
			name:    "truncated rss",
			body:    `<rss><channel><item><title>x</title></item></channel>`,
			wantPfx: "jackett xml:",
		},
		{
			name:    "empty body",
			body:    "",
			wantPfx: "jackett xml:",
		},
		{
			name:    "json body",
			body:    `{"error":"Invalid API key"}`,
			wantPfx: "jackett xml:",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseTorznabSearchBody(strings.NewReader(tc.body), 1<<20)
			if err == nil {
				t.Fatal("expected an error")
			}
			if tc.want != "" && err.Error() != tc.want {
				t.Errorf("error = %q, want %q", err, tc.want)
			}
			if tc.wantPfx != "" && !strings.HasPrefix(err.Error(), tc.wantPfx) {
				t.Errorf("error = %q, want prefix %q", err, tc.wantPfx)
			}
		})
	}
}

func TestParseTorznabSearchBodyLimit(t *testing.T) {
	// The parser must reject both an oversized body it reads through and
	// trailing bytes after a complete document.
	oversized := `<rss><channel>` + strings.Repeat(`<item><title>x</title></item>`, 80) + `</channel></rss>`
	if _, err := parseTorznabSearchBody(strings.NewReader(oversized), 256); err == nil || !strings.Contains(err.Error(), "response body exceeds 256 bytes") {
		t.Errorf("oversized body error = %v, want size-limit error", err)
	}
	trailing := `<rss><channel></channel></rss>` + strings.Repeat(" ", 200)
	if _, err := parseTorznabSearchBody(strings.NewReader(trailing), 64); err == nil || !strings.Contains(err.Error(), "response body exceeds 64 bytes") {
		t.Errorf("trailing payload error = %v, want size-limit error", err)
	}
}

type failingReader struct {
	data []byte
	err  error
}

func (r *failingReader) Read(p []byte) (int, error) {
	if len(r.data) > 0 {
		n := copy(p, r.data)
		r.data = r.data[n:]
		return n, nil
	}
	return 0, r.err
}

func TestParseTorznabSearchBodyReadError(t *testing.T) {
	r := &failingReader{data: []byte(`<rss><channel><item><title>x`), err: errors.New("connection reset")}
	_, err := parseTorznabSearchBody(r, 1<<20)
	if err == nil || !strings.Contains(err.Error(), "jackett read: connection reset") {
		t.Errorf("read error = %v, want wrapped transport error", err)
	}
}

// Ensure the streaming decoder does not accidentally share the fixture's
// bytes with callers after the reader is consumed.
func TestDecodeTorznabDoesNotRetainInputBuffer(t *testing.T) {
	buf := []byte(`<rss><channel><item><title>alpha</title></item></channel></rss>`)
	decoded, err := decodeTorznab(bytes.NewReader(buf))
	if err != nil {
		t.Fatal(err)
	}
	for i := range buf {
		buf[i] = 'x'
	}
	if got := decoded.Channel.Items[0].Title; got != "alpha" {
		t.Errorf("title after source buffer mutation = %q, want alpha", got)
	}
}

var _ io.Reader = (*failingReader)(nil)

func torznabBenchFeed(items int) []byte {
	var sb strings.Builder
	sb.WriteString(`<?xml version="1.0" encoding="UTF-8"?><rss version="2.0" xmlns:torznab="http://torznab.com/schemas/2015/feed"><channel>`)
	for i := 0; i < items; i++ {
		fmt.Fprintf(&sb, `<item><title>[豌豆字幕组] slime 第%02d集 [1080p][简体]</title><guid>magnet:?xt=urn:btih:%040x&amp;dn=x</guid><link>http://example.test/%d</link><pubDate>Mon, 05 Jan 2026 10:00:00 +0800</pubDate><size>%d</size><jackettindexer id="dmhy">动漫花园</jackettindexer><torznab:attr name="seeders" value="%d"/><torznab:attr name="peers" value="5"/></item>`, i+1, i+1, i, 1500000000+i, 50+i%50)
	}
	sb.WriteString(`</channel></rss>`)
	return []byte(sb.String())
}

func BenchmarkDecodeTorznab(b *testing.B) {
	feed := torznabBenchFeed(60)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := decodeTorznab(bytes.NewReader(feed)); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkXMLUnmarshalTorznabReference records the old reflective path so the
// streaming parser's cost can be compared directly on the same machine.
func BenchmarkXMLUnmarshalTorznabReference(b *testing.B) {
	feed := torznabBenchFeed(60)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var rssData rss
		if err := xml.Unmarshal(feed, &rssData); err != nil {
			b.Fatal(err)
		}
	}
}
