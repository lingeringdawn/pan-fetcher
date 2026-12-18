package keywordfilter

import (
	"reflect"
	"testing"
)

func TestSplitGroupsPlain(t *testing.T) {
	got := SplitGroups("group:LoliHouse language:简日内封 res:1080p")
	want := []string{"group:LoliHouse", "language:简日内封", "res:1080p"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

func TestSplitGroupsQuotedSpaceKept(t *testing.T) {
	got := SplitGroups(`group:LoliHouse source:"WebRip 1080p HEVC-10bit AAC" language:简繁外挂字幕`)
	want := []string{"group:LoliHouse", "source:WebRip 1080p HEVC-10bit AAC", "language:简繁外挂字幕"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

func TestSplitGroupsQuoteAndPipe(t *testing.T) {
	got := SplitGroups(`source:"WebRip 1080p|AAC" codec:FLAC`)
	want := []string{"source:WebRip 1080p|AAC", "codec:FLAC"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

func TestSplitGroupsEscapes(t *testing.T) {
	got := SplitGroups(`other:"say \"hi\" \\ bye" group:X`)
	want := []string{`other:say "hi" \ bye`, "group:X"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

func TestSplitGroupsUnclosedQuoteRunsToEnd(t *testing.T) {
	got := SplitGroups(`group:X language:"简日 内封`)
	want := []string{"group:X", "language:简日 内封"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

func TestSplitGroupsEmpty(t *testing.T) {
	if got := SplitGroups("   "); len(got) != 0 {
		t.Fatalf("got %#v", got)
	}
}

func TestQuoteValue(t *testing.T) {
	cases := map[string]string{
		"LoliHouse":                   "LoliHouse",
		"简繁外挂字幕":                      "简繁外挂字幕",
		"WebRip 1080p HEVC-10bit AAC": `"WebRip 1080p HEVC-10bit AAC"`,
		`a "b" c`:                     `"a \"b\" c"`,
		`a\b`:                         `a\b`, // no need to quote without spaces/quotes
	}
	for in, want := range cases {
		if got := QuoteValue(in); got != want {
			t.Errorf("QuoteValue(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestQuoteThenSplitRoundTrip(t *testing.T) {
	values := []string{"LoliHouse", "WebRip 1080p HEVC-10bit AAC", `a "quoted" tag`, `back\slash tag`}
	for _, v := range values {
		kw := "source:" + QuoteValue(v)
		got := SplitGroups(kw)
		if len(got) != 1 {
			t.Fatalf("SplitGroups(%q) = %#v", kw, got)
		}
		if got[0] != "source:"+v {
			t.Errorf("round trip %q → %q", v, got[0])
		}
	}
}
