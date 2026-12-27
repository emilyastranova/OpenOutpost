// Package content finds and downloads archives from Kiwix while there is
// still an Internet connection.
package content

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"
)

// Item is an archive worth having. Sizes were taken from the Kiwix catalog in
// December 2026, so that space can be planned offline. The current size is
// looked up before downloading.
type Item struct {
	Name, Flavour string
	Title, Why    string
	Edition       string // what this flavour leaves out
	Bytes         int64
	Titles        uint32 // rough, for estimating the search index
}

func (i Item) ID() string {
	if i.Flavour == "" {
		return i.Name
	}
	return i.Name + ":" + i.Flavour
}

type Group struct {
	Title string
	Items []Item
}

const (
	mb    = 1_000_000
	gb    = 1000 * mb
	intro = "Introductions only"
	words = "Full text, no pictures"
	full  = "Full text with pictures"
)

var Essentials = []Group{
	{"Health", []Item{
		{"zimgit-medicine_en", "", "Medical Library", "Field medicine and first aid manuals, as PDFs", "", 70 * mb, 100},
		{"irp.fas.org_en_military-medicine", "", "Military Medicine", "Treating injuries far from a hospital", "", 65 * mb, 200},
		{"wikipedia_en_medicine", "mini", "WikiMed medical encyclopedia", "Every medical article on Wikipedia", intro, 174 * mb, 75000},
		{"wikipedia_en_medicine", "nopic", "WikiMed medical encyclopedia", "Every medical article on Wikipedia", words, 1048 * mb, 75000},
		{"wikipedia_en_medicine", "maxi", "WikiMed medical encyclopedia", "Every medical article on Wikipedia", full, 1864 * mb, 75000},
		{"mdwiki_en_all", "maxi", "MDWiki", "Medical articles reviewed by health workers", full, 2303 * mb, 75000},
		{"medlineplus.gov_en_all", "", "MedlinePlus", "Plain-language health and medicine information from the US National Library of Medicine", "", 1945 * mb, 30000},
	}},
	{"Water, food and shelter", []Item{
		{"zimgit-water_en", "", "Water Treatment Library", "Finding, cleaning and storing water", "", 21 * mb, 50},
		{"zimgit-food-preparation_en", "", "Food for Preppers", "Preserving, storing and cooking food", "", 98 * mb, 100},
		{"zimgit-post-disaster_en", "", "Post Disaster Resource Library", "Rebuilding shelter, power, water and sanitation", "", 645 * mb, 500},
		{"usda-2015_en", "", "Guide to Home Canning", "Canning food without poisoning anyone, from the US Department of Agriculture", "", 20 * mb, 10},
		{"foss.cooking_en_all", "", "FOSS Cooking", "Simple recipes", "", 30 * mb, 300},
		{"gardening.stackexchange.com_en_all", "", "Gardening Q&A", "Growing food, soil and pests", "", 933 * mb, 60000},
		{"gardenology.org_en_all", "full", "Gardenology", "An encyclopedia of plants and how to grow them", "", 113 * mb, 44000},
		{"wikivet.net_en_all", "maxi", "WikiVet", "Illnesses of farm animals and pets", full, 57 * mb, 9500},
		{"gutenberg_en_lcc-s", "", "Old books on farming, hunting and fishing", "Farming, animals, forestry, trapping and angling, from Project Gutenberg. Over 100 years old in part, so check health advice elsewhere", "", 3422 * mb, 1300},
		{"outdoors.stackexchange.com_en_all", "", "The Great Outdoors Q&A", "Camping, navigation and survival", "", 142 * mb, 25000},
	}},
	{"Starting over", []Item{
		{"cd3wdproject.org_en_all", "", "CD3WD", "Over 900 practical handbooks: farming, fish, food storage, water, building, wiring, metal and wood work, and health", "", 572 * mb, 12800},
		{"wikibooks_en_all", "maxi", "Wikibooks", "Textbooks and manuals: electronics, first aid, outdoor survival, fishing, school subjects and more", full, 4740 * mb, 131000},
		{"wikibooks_en_all", "nopic", "Wikibooks", "Textbooks and manuals. Without the diagrams, the electronics chapters are hard to follow", words, 3545 * mb, 131000},
		{"wikiciv_en_all", "maxi", "WikiCiv", "How to make things from scratch, each step building on the last", full, 5 * mb, 440},
		{"solar.lowtechmagazine.com_mul_all", "", "Low-tech Magazine", "Older ways of heating, building, storing and moving things that still work", "", 701 * mb, 1500},
		{"gutenberg_en_lcc-t", "", "Old books on trades and engineering", "Building, machines, crafts and housekeeping, from Project Gutenberg. Many are over 100 years old", "", 9566 * mb, 2600},
		{"survivorlibrary.com_en_all", "", "Survivor Library", "Thousands of scanned books on trades from before electricity. Needs a drive larger than 256 GB", "", 220348 * mb, 11800},
	}},
	{"Repair, power and radio", []Item{
		{"ifixit_en_all", "", "iFixit", "Step-by-step repair guides with photos", "", 4261 * mb, 60000},
		{"diy.stackexchange.com_en_all", "", "Home Improvement Q&A", "Wiring, plumbing and building", "", 2086 * mb, 250000},
		{"mechanics.stackexchange.com_en_all", "", "Motor Vehicle Q&A", "Keeping vehicles running", "", 342 * mb, 90000},
		{"appropedia_en_all", "maxi", "Appropedia", "Low-cost technology you can build yourself", full, 582 * mb, 20000},
		{"energypedia_en_all", "maxi", "energypedia", "Small-scale solar, wind, water and biogas power", full, 800 * mb, 10000},
		{"ham.stackexchange.com_en_all", "", "Amateur Radio Q&A", "Antennas, bands and faults, for people who know the basics. Beginners can start with the outpost's own lesson on radio", "", 77 * mb, 15000},
		{"rabbitwaves.ca_en_all", "", "Rabbit Waves", "Morse code, signal flags, ground to air signals and first aid as comics", "", 81 * mb, 20},
		{"electronics.stackexchange.com_en_all", "", "Electronics Q&A", "Circuits, parts and faults, for people who know the basics", "", 4261 * mb, 326000},
		{"zimgit-knots_en", "", "A Library of Knots", "Knots and rope work", "", 28 * mb, 50},
	}},
	{"Computers and networks", []Item{
		{"freecodecamp_en_all", "", "freeCodeCamp", "JavaScript from the first line, with exercises. For HTML and CSS, take MDN too", "", 12 * mb, 996},
		{"gobyexample.com_en_all", "", "Go by Example", "The language that OpenOutpost is written in, in short programs", "", 1 * mb, 87},
		{"devdocs_en_go", "", "Go reference", "Everything that comes with Go", "", 2 * mb, 199},
		{"devdocs_en_html", "", "HTML reference", "Every element of a web page", "", 2 * mb, 252},
		{"devdocs_en_css", "", "CSS reference", "How web pages get their looks", "", 3 * mb, 1029},
		{"devdocs_en_javascript", "", "JavaScript reference", "The language of web pages and plugins", "", 3 * mb, 1301},
		{"devdocs_en_dom", "", "Browser reference", "What JavaScript can do with a page in the browser", "", 12 * mb, 8108},
		{"devdocs_en_http", "", "HTTP reference", "How browsers and servers talk", "", 2 * mb, 377},
		{"devdocs_en_git", "", "Git reference", "Keeping track of changes to code", "", 2 * mb, 208},
		{"devdocs_en_bash", "", "Bash reference", "Commands and scripts in a Linux terminal", "", 1 * mb, 132},
		{"devdocs_en_man", "", "Linux manual pages", "What each command does, with all its options", "", 30 * mb, 12626},
		{"developer.mozilla.org_en_all", "", "MDN Web Docs", "HTML, CSS and JavaScript, from first lessons to every detail", "", 588 * mb, 15274},
		{"archlinux_en_all", "maxi", "ArchWiki", "Setting up and repairing Linux. Most of it helps with other kinds of Linux too", full, 38 * mb, 16485},
		{"openwrt.org_en_all", "", "OpenWrt", "Putting free software on routers, and setting up Wi-Fi and networks with it", "", 520 * mb, 29515},
		{"cloudflare.com_en_learning-center", "", "How the Internet works", "Short lessons from Cloudflare on networks, names, security and attacks", "", 300 * mb, 692},
		{"networkengineering.stackexchange.com_en_all", "", "Network Engineering Q&A", "Cables, switches, routers and addresses, for people who know the basics", "", 130 * mb, 31476},
		{"raspberrypi.stackexchange.com_en_all", "", "Raspberry Pi Q&A", "Starting, storage, power and faults", "", 299 * mb, 77173},
		{"unix.stackexchange.com_en_all", "", "Unix & Linux Q&A", "Commands, files, services and faults", "", 1316 * mb, 414242},
		{"serverfault.com_en_all", "", "Server Fault", "Questions and answers on running servers and networks", "", 1636 * mb, 547257},
		{"opendatastructures.org_en_all", "", "Open Data Structures", "A textbook on how programs keep and find things", "", 116 * mb, 1187},
		{"stackoverflow.com_en_all", "", "Stack Overflow", "Millions of answers on programming. Too large for the sets. Needs a drive larger than 128 GB", "", 114856 * mb, 30594570},
	}},
	{"General knowledge", []Item{
		{"wikipedia_en_top", "mini", "Best of Wikipedia", "The most-read articles", intro, 297 * mb, 100000},
		{"wikipedia_en-simple_all", "nopic", "Wikipedia in simple English", "Shorter and easier to read", words, 1095 * mb, 400000},
		{"wikipedia_en-simple_all", "maxi", "Wikipedia in simple English", "Shorter and easier to read", full, 3121 * mb, 400000},
		{"wikipedia_en_top", "maxi", "Best of Wikipedia", "The most-read articles", full, 7748 * mb, 100000},
		{"wikipedia_en_all", "mini", "All of Wikipedia", "Every article in English", intro, 14387 * mb, 7100000},
		{"wikipedia_en_all", "nopic", "All of Wikipedia", "Every article in English", words, 52691 * mb, 7100000},
		{"wikipedia_en_all", "maxi", "All of Wikipedia", "Every article in English", full, 127418 * mb, 7100000},
		{"wikivoyage_en_all", "maxi", "Wikivoyage", "Places, maps and travel", full, 1081 * mb, 35000},
		{"wiktionary_en-simple_all", "nopic", "Simple English dictionary", "Word meanings", words, 31 * mb, 60000},
		{"phet_en_all", "", "PhET", "Interactive science lessons", "", 115 * mb, 200},
	}},
	{"Lessons and talks on video", []Item{
		{"khanacademy_en_all", "", "Khan Academy", "Video lessons and exercises in maths, science, history and more, from first school years to university. Give the download several days, and use a drive larger than 256 GB", "", 180007 * mb, 34291},
		{"ted_mul_reproductive-health", "", "TED talks on reproductive health", "A handful of talks", "", 61 * mb, 7},
		{"ted_mul_microbes", "", "TED talks on microbes", "A dozen talks", "", 98 * mb, 12},
		{"ted_mul_solar-energy", "", "TED talks on solar energy", "About 50 talks", "", 548 * mb, 47},
		{"ted_mul_vaccines", "", "TED talks on vaccines", "About 60 talks", "", 704 * mb, 62},
	}},
}

// Preset is a starting selection for a given amount of space.
type Preset struct {
	ID, Title, For string
	Items          []string
}

// Each set has everything in the ones before it, apart from smaller editions
// of the same archive.
var (
	basics = []string{"zimgit-medicine_en", "irp.fas.org_en_military-medicine", "zimgit-water_en", "zimgit-food-preparation_en", "usda-2015_en", "cd3wdproject.org_en_all", "wikiciv_en_all:maxi", "wikivet.net_en_all:maxi", "rabbitwaves.ca_en_all", "ham.stackexchange.com_en_all", "zimgit-knots_en", "wiktionary_en-simple_all:nopic",
		// Enough to repair and change an outpost, and small enough for every set.
		"freecodecamp_en_all", "gobyexample.com_en_all", "devdocs_en_go", "devdocs_en_html", "devdocs_en_css", "devdocs_en_javascript", "devdocs_en_dom", "devdocs_en_http", "devdocs_en_git", "devdocs_en_bash", "devdocs_en_man"}
	solid = with(basics, "wikipedia_en_medicine:maxi", "zimgit-post-disaster_en", "outdoors.stackexchange.com_en_all", "appropedia_en_all:maxi", "mechanics.stackexchange.com_en_all", "gardenology.org_en_all:full", "foss.cooking_en_all", "wikibooks_en_all:maxi",
		"developer.mozilla.org_en_all", "archlinux_en_all:maxi", "openwrt.org_en_all", "cloudflare.com_en_learning-center", "networkengineering.stackexchange.com_en_all", "raspberrypi.stackexchange.com_en_all")
	town = with(solid, "gutenberg_en_lcc-s", "gutenberg_en_lcc-t", "solar.lowtechmagazine.com_mul_all", "ifixit_en_all", "diy.stackexchange.com_en_all", "electronics.stackexchange.com_en_all", "gardening.stackexchange.com_en_all", "energypedia_en_all:maxi", "medlineplus.gov_en_all", "wikivoyage_en_all:maxi", "phet_en_all",
		"unix.stackexchange.com_en_all", "serverfault.com_en_all", "opendatastructures.org_en_all")
)

func with(set []string, more ...string) []string { return append(slices.Clone(set), more...) }

var Presets = []Preset{
	{"small", "Bare essentials", "Fits a 2 GB card or an old phone", with(basics, "wikipedia_en_medicine:mini", "wikipedia_en_top:mini")},
	{"medium", "Solid start", "Fits a 16 GB card", with(solid, "wikipedia_en-simple_all:nopic")},
	{"large", "Town library", "Fits a 128 GB drive", with(town, "wikipedia_en_all:nopic")},
	{"school", "Town library and school", "With Khan Academy on video. Needs a 512 GB drive", with(town, "wikipedia_en_all:nopic", "khanacademy_en_all")},
	{"huge", "Everything but the videos", "Needs a 256 GB drive", with(town, "mdwiki_en_all:maxi", "wikipedia_en-simple_all:maxi", "wikipedia_en_all:maxi")},
}

// Find returns a listed item by ID.
func Find(id string) (Item, bool) {
	for _, g := range Essentials {
		for _, i := range g.Items {
			if i.ID() == id {
				return i, true
			}
		}
	}
	return Item{}, false
}

func (p Preset) Bytes() (n int64) {
	for _, id := range p.Items {
		i, _ := Find(id)
		n += i.Bytes
	}
	return n
}

// Entry is an archive as currently offered by Kiwix.
type Entry struct {
	Name, Flavour, Title, Summary, Language string
	Issued                                  string
	Titles                                  uint32
	Bytes                                   int64
	URL                                     string
}

func (e Entry) ID() string { return Item{Name: e.Name, Flavour: e.Flavour}.ID() }

// Client talks to the Kiwix catalog. Nothing is contacted unless an operator
// asks for it.
type Client struct {
	Base string // catalog address
	HTTP *http.Client
	// Allowed reports whether an address may be downloaded from.
	Allowed func(*url.URL) bool
}

func Kiwix() *Client {
	return &Client{
		Base: "https://opds.library.kiwix.org",
		HTTP: &http.Client{Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, TLSHandshakeTimeout: 20 * time.Second, ResponseHeaderTimeout: time.Minute, IdleConnTimeout: time.Minute}},
		Allowed: func(u *url.URL) bool {
			return u.Scheme == "https" && strings.HasSuffix(u.Hostname(), ".kiwix.org")
		},
	}
}

var ErrOffline = errors.New("could not reach Kiwix. This needs an Internet connection")

func (c *Client) get(ctx context.Context, u string, h ...string) (*http.Response, error) {
	r, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, err
	}
	r.Header.Set("User-Agent", "OpenOutpost")
	for i := 0; i+1 < len(h); i += 2 {
		r.Header.Set(h[i], h[i+1])
	}
	return c.HTTP.Do(r)
}

func (c *Client) query(ctx context.Context, v url.Values) ([]Entry, error) {
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	res, err := c.get(ctx, c.Base+"/catalog/v2/entries?"+v.Encode())
	if err != nil {
		return nil, ErrOffline
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("the Kiwix catalog answered with an error (%d). Try again later", res.StatusCode)
	}
	var feed struct {
		Entries []struct {
			Title    string `xml:"title"`
			Summary  string `xml:"summary"`
			Name     string `xml:"name"`
			Flavour  string `xml:"flavour"`
			Language string `xml:"language"`
			Issued   string `xml:"issued"`
			Articles uint32 `xml:"articleCount"`
			Links    []struct {
				Type   string `xml:"type,attr"`
				Href   string `xml:"href,attr"`
				Length int64  `xml:"length,attr"`
			} `xml:"link"`
		} `xml:"entry"`
	}
	if err := xml.NewDecoder(res.Body).Decode(&feed); err != nil {
		return nil, errors.New("the Kiwix catalog sent something this version cannot read")
	}
	var out []Entry
	for _, e := range feed.Entries {
		for _, l := range e.Links {
			if l.Type != "application/x-zim" {
				continue
			}
			u, err := url.Parse(strings.TrimSuffix(l.Href, ".meta4"))
			if err != nil || !c.Allowed(u) || !strings.HasSuffix(u.Path, ".zim") || strings.HasPrefix(path.Base(u.Path), ".") {
				continue
			}
			issued, _, _ := strings.Cut(e.Issued, "T")
			out = append(out, Entry{e.Name, e.Flavour, e.Title, e.Summary, e.Language, issued, e.Articles, l.Length, u.String()})
		}
	}
	return out, nil
}

// Search looks through everything Kiwix offers.
func (c *Client) Search(ctx context.Context, q, lang string) ([]Entry, error) {
	v := url.Values{"count": {"60"}}
	if q != "" {
		v.Set("q", q)
	}
	if lang != "" {
		v.Set("lang", lang)
	}
	return c.query(ctx, v)
}

// Current finds the edition of an archive that is offered now.
func (c *Client) Current(ctx context.Context, id string) (Entry, error) {
	name, flavour, _ := strings.Cut(id, ":")
	l, err := c.query(ctx, url.Values{"name": {name}, "count": {"20"}})
	if err != nil {
		return Entry{}, err
	}
	for _, e := range l {
		if e.Name == name && e.Flavour == flavour {
			return e, nil
		}
	}
	return Entry{}, ErrGone
}
