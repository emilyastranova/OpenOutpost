package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"time"

	"openoutpost/internal/store"
)

// Sample content for trying things out. What was added is written down, so
// that it can be taken away again without touching anything real.

type demoRecord struct {
	IDs      []string        `json:"ids"`
	Name     string          `json:"name"`     // before the demo
	Branding Branding        `json:"branding"` // before the demo
	Sample   Branding        `json:"sample_branding"`
	Enabled  map[string]bool `json:"enabled"` // plugins the demo turned on
}

const demoName = "Cedar Hollow"

func (s *Server) demoFile() string { return filepath.Join(s.opt.DataDir, "demo.json") }

func (s *Server) AddDemo() error {
	if _, err := os.Stat(s.demoFile()); err == nil {
		return errors.New("the sample content is already there. Remove it first with: openoutpost demo remove")
	}
	c := s.config()
	rec := demoRecord{Name: c.Name, Branding: c.Branding, Enabled: map[string]bool{}}
	keep := func() error {
		b, _ := json.MarshalIndent(rec, "", " ")
		return store.WriteFile(s.demoFile(), b, 0o644)
	}
	if err := keep(); err != nil {
		return err
	}
	defer func() { s.db.Now = time.Now }()
	add := func(ago time.Duration, r store.Record) (string, error) {
		s.db.Now = func() time.Time { return time.Now().Add(-ago) }
		out, err := s.contribute(r)
		if err != nil {
			return "", fmt.Errorf("%s: %w", r.Title, err)
		}
		rec.IDs = append(rec.IDs, out.ID)
		return out.ID, keep()
	}
	photo := func(m image.Image, full bool, caption string) (store.Image, error) {
		var b bytes.Buffer
		if err := png.Encode(&b, m); err != nil {
			return store.Image{}, err
		}
		im, err := s.saveImage(b.Bytes(), full)
		im.Caption = caption
		return im, err
	}
	townMap, err := photo(drawMap(), true, "Hand-drawn map of the town. Wells are blue, the clinic is red, and the school is yellow.")
	if err != nil {
		return err
	}
	valley, err := photo(drawValley(), false, "The valley at dusk, seen from the north ridge")
	if err != nil {
		return err
	}
	panel, err := photo(drawWiring(), true, "Wiring sketch: panel, controller, battery and load")
	if err != nil {
		return err
	}

	const h, d = time.Hour, 24 * time.Hour
	type sample struct {
		ago     time.Duration
		r       store.Record
		replies []store.Record
		act     string
	}
	for _, x := range []sample{
		{9 * d, store.Record{Kind: "page", Author: "Marisol", Title: "Map of town wells", Body: "Drawn from memory and checked by walking it. Tell me if something has moved.\n\n| Well | Where | Notes |\n|---|---|---|\n| North | Behind the school | Hand pump |\n| Mill | By the old mill | Busy in the mornings |\n| Ridge | Top of Ridge Road | Steep, bring a cart |", Images: []store.Image{townMap}}, nil, store.Endorse},
		{8 * d, store.Record{Kind: "page", Author: "Theo", Title: "How the library solar panel is wired", Body: "In case someone needs to look after it when I am away.\n\n1. Panel on the roof\n2. Charge controller in the hall cupboard\n3. Battery on the shelf below\n4. One outlet for the outpost and one for phones\n\nThe fuse is taped inside the cupboard door.", Images: []store.Image{panel}}, nil, ""},
		{7 * d, store.Record{Kind: "page", Author: "Anonymous", Title: "Songs for the harvest supper", Body: "Add yours below.\n\n- The one about the ferry\n- Anything with a chorus\n- Nothing by Rob, please"}, nil, ""},
		{7 * d, store.Record{Kind: "page", Category: collectionKind, Author: "Anna", Title: "Anna's Crowdsourced Recipes", Body: "Things we cook with what we have. Add yours, and say how many it feeds."}, []store.Record{
			{Author: "Anna", Title: "Potato soup for twelve", Body: "Feeds twelve, or six who have been hauling wood.\n\n- 3 kg potatoes\n- 6 onions\n- 1 litre of milk, or water\n- Salt, and dill if there is any\n\n1. Fry the onions slowly until they are brown.\n2. Add the potatoes in cubes, and water to cover them.\n3. Cook for 25 minutes, mash half of it, and stir in the milk."},
			{Author: "Walt", Title: "Flatbread without an oven", Body: "Makes eight.\n\n- 4 cups of flour\n- 1 teaspoon of salt\n- 1 1/2 cups of warm water\n\nKnead, rest for half an hour, roll thin and cook in a dry pan until it blisters."},
			{Author: "Priya", Title: "Red lentils with garlic", Body: "Feeds four.\n\nCook two cups of lentils in six cups of water. Fry five cloves of garlic with cumin, and pour it over at the end."}}, ""},
		{6 * d, store.Record{Kind: "post", Category: "offer", Author: "Dee", Title: "Spare tomato and squash seedlings", Body: "About thirty of each. Bring your own pots. I am at the blue house on Mill Lane, most evenings."}, []store.Record{
			{Author: "Sam O.", Body: "Could I take six tomatoes? I have eggs to swap."}, {Author: "Dee", Body: "Yes, and yes please to the eggs."}}, ""},
		{5 * d, store.Record{Kind: "post", Category: "note", Author: "Priya", Title: "View from the north ridge last night", Body: "Clear all the way to the coast.", Images: []store.Image{valley}}, []store.Record{{Author: "Marisol", Body: "Beautiful. Was the path dry?"}}, ""},
		{4 * d, store.Record{Kind: "post", Category: "need", Author: "Cedar Hollow School", Title: "Looking for chalk, pencils and a wall clock", Body: "Anything you can spare. Leave it at the front desk before nine or after three."}, []store.Record{{Author: "Ines", Body: "I have a clock that runs ten minutes fast. Does that help?"}, {Author: "Cedar Hollow School", Body: "Only if the students never find out."}}, ""},
		{3 * d, store.Record{Kind: "post", Category: "notice", Author: "Bridge crew", Title: "Footbridge closed Thursday morning", Body: "We are replacing six planks between **8:00 and noon**. Use the road bridge until then."}, nil, store.Pin},
		{2 * d, store.Record{Kind: "post", Category: "need", Author: "Walt", Title: "Lost: grey cat, answers to Biscuit", Body: "Last seen near the mill. Friendly, but will pretend not to know you."}, []store.Record{{Author: "Priya", Body: "Saw a grey cat asleep in the feed store window this morning."}, {Author: "Walt", Body: "That is him. Thank you!"}}, ""},
		{26 * h, store.Record{Kind: "post", Category: "news", Author: "Radio club", Title: "New repeater is up on Ridge Road", Body: "Reports from Mill Lane and the south farms would help us most. We listen every evening at seven."}, []store.Record{{Author: "South farm", Body: "Loud and clear from the barn. A little noisy in the kitchen."}}, store.Endorse},
		{5 * h, store.Record{Kind: "post", Category: "offer", Author: "Ines", Title: "Sewing and mending circle on Sundays", Body: "Town hall, two o'clock. Beginners are welcome. We have needles, but bring thread if you can."}, nil, ""},
		{h, store.Record{Kind: "post", Category: "notice", Author: "OpenOutpost", Title: "This is sample content", Body: "Cedar Hollow does not exist. Its people, places and phone numbers were made up so you can try things out.\n\nTo take it all away, stop the outpost and run:\n\n    openoutpost demo remove"}, nil, store.Pin},
		{3 * h, store.Record{Kind: store.Bulletin, Category: "notice", Author: demoName, Title: "Water will be off on Friday from 9 to 11", Body: "We are replacing the valve on Main Street. Fill a jug the evening before.", Expires: time.Now().Add(5 * d).Unix()}, nil, ""},
		{6 * d, store.Record{Kind: store.Place, Category: "health", Author: "Town Hall", Title: "Cedar Hollow Clinic", Body: "Walk-in care, Monday to Saturday, 8:00 to 18:00.", Geo: &store.Geo{Lat: 38.5722, Lon: -109.5532}}, nil, store.Endorse},
		{6 * d, store.Record{Kind: store.Place, Category: "water", Author: "Marisol", Title: "North well", Body: "Hand pump behind the school. Clean when last tested.", Geo: &store.Geo{Lat: 38.5786, Lon: -109.5478}}, nil, ""},
		{5 * d, store.Record{Kind: store.Place, Category: "water", Author: "Marisol", Title: "Mill well", Body: "Busy in the mornings.", Geo: &store.Geo{Lat: 38.5668, Lon: -109.5571}}, nil, ""},
		{5 * d, store.Record{Kind: store.Place, Category: "meeting", Author: "Town Hall", Title: "Meeting point: school field", Body: "Come here if you have to leave home and cannot reach anyone.", Geo: &store.Geo{Lat: 38.5801, Lon: -109.5462}}, nil, store.Endorse},
		{4 * d, store.Record{Kind: store.Place, Category: "power", Author: "Theo", Title: "Phone charging at the library", Body: "Four outlets, whenever the sun is out.", Geo: &store.Geo{Lat: 38.5747, Lon: -109.5494}}, nil, ""},
		{2 * d, store.Record{Kind: store.Place, Category: "closed", Author: "Bridge crew", Title: "Footbridge closed", Body: "Use the road bridge.", Geo: &store.Geo{Lat: 38.5699, Lon: -109.5497}, Expires: time.Now().Add(4 * d).Unix()}, nil, ""},
		{2 * d, store.Record{Kind: store.Place, Category: "radio", Author: "Radio club", Title: "Ridge Road repeater", Body: "", Geo: &store.Geo{Lat: 38.5843, Lon: -109.5377}}, nil, ""},
	} {
		id, err := add(x.ago, x.r)
		if err != nil {
			return err
		}
		for i, r := range x.replies {
			r.Kind, r.Parent = store.Reply, id
			if isCollection(x.r) {
				r.Kind = store.Page
			}
			if _, err := add(x.ago-time.Duration(i+1)*40*time.Minute, r); err != nil {
				return err
			}
		}
		if x.act != "" {
			if err := s.db.Moderate(id, x.act); err != nil {
				return err
			}
		}
	}

	now := time.Now()
	entry := func(i int, kind, name, group, does, phone, place, hours string, ok bool) map[string]any {
		return map[string]any{"id": fmt.Sprintf("sample-%02d", i), "time": now.Add(-time.Duration(i) * d).UnixMilli(), "sample": true,
			"kind": kind, "name": name, "group": group, "does": does, "phone": phone, "place": place, "hours": hours, "confirmed": ok}
	}
	if err := s.demoData("directory", "entries", []map[string]any{
		entry(1, "service", "Cedar Hollow Clinic", "Health", "Walk-in care and a small pharmacy", "555-0100", "12 Main Street", "Mon to Sat, 8:00 to 18:00", true),
		entry(2, "service", "Volunteer Fire Company", "Government", "Fire and rescue", "555-0101", "Station Road", "Always", true),
		entry(3, "service", "Town Hall", "Government", "Records, permits and meeting rooms", "555-0102", "1 Main Street", "Mon to Fri, 9:00 to 16:00", true),
		entry(4, "business", "Alder Feed and Seed", "Food and farming", "Animal feed, seed and garden tools", "555-0110", "Mill Lane", "Tue to Sat", false),
		entry(5, "business", "Okafor Bicycle Repair", "Repairs and building", "Bicycles, carts and wheelchairs", "555-0111", "Behind the bakery", "Afternoons", true),
		entry(6, "business", "Hollow Bakery", "Food and farming", "Bread from six in the morning until it runs out", "555-0112", "4 Main Street", "Daily", false),
		entry(7, "business", "Lindqvist Carpentry", "Repairs and building", "Doors, roofs and furniture", "555-0113", "Ridge Road", "", false),
		entry(8, "business", "Night Owl Taxi", "Transport", "Rides and deliveries, one van", "Radio channel 7", "", "Evenings", false),
		entry(9, "person", "Marisol Vega", "Teaching and childcare", "Spanish lessons, any age", "555-0120", "Near the school", "", false),
		entry(10, "person", "Theo Brandt", "Power and radio", "Solar panels, batteries and small electronics", "555-0121", "", "", false),
		entry(11, "person", "Priya Nair", "Other", "Walks the north ridge most days and takes letters", "555-0122", "North end", "", false),
		entry(12, "person", "Walt Emery", "Other", "", "555-0123", "Mill Lane", "", false),
	}); err != nil {
		return err
	}
	job := func(i int, kind, title, details, pay, place, contact, name string, days int, filled bool) map[string]any {
		return map[string]any{"id": fmt.Sprintf("sample-%02d", i), "sample": true, "kind": kind, "title": title, "details": details, "pay": pay, "place": place,
			"contact": contact, "name": name, "filled": filled, "time": now.Add(-time.Duration(i) * d).UnixMilli(), "ends": now.Add(time.Duration(days) * d).UnixMilli()}
	}
	if err := s.demoData("jobs", "jobs", []map[string]any{
		job(1, "help", "Two people for roof repairs at the school", "About three days of work. Tools are provided, and lunch is included.\n\n- Must be comfortable on a ladder\n- Start when the weather clears", "120 a day", "School, North Road", "555-0102, ask for Jo", "Town Hall", 21, false),
		job(2, "help", "Baker's helper, early mornings", "Four to nine, three days a week. We will teach you.", "15 an hour and bread", "Hollow Bakery", "555-0112", "Hollow Bakery", 28, false),
		job(3, "help", "Someone to watch two goats for a week", "They are charming and cannot be trusted near laundry.", "Trade for cheese", "Mill Lane", "555-0125", "Dee", 9, false),
		job(4, "help", "Digging out the mill race", "Done, thank you everyone.", "", "Old mill", "555-0102", "Town Hall", 5, true),
		job(5, "work", "Experienced welder, own equipment", "Gates, trailers and farm machinery. I can travel.", "Open to offers", "Anywhere in the valley", "555-0126", "R. Castellanos", 60, false),
		job(6, "work", "Childcare, weekday afternoons", "Six years of experience, and I am good with homework.", "", "Town centre", "555-0127", "Amara", 25, false),
	}); err != nil {
		return err
	}
	ms := func(ago time.Duration) int64 { return now.Add(-ago).UnixMilli() }
	holder := func(id, name, kind, place, contact string, open bool) map[string]any {
		return map[string]any{"id": id, "name": name, "kind": kind, "place": place, "contact": contact, "open": open, "time": ms(9 * d), "sample": true}
	}
	if err := s.demoData("supplies", "holders", []map[string]any{
		holder("sample-clinic", "Cedar Hollow Clinic", "Clinic", "12 Main Street", "555-0100", false),
		holder("sample-hall", "Town Hall store", "Town store", "Basement, 1 Main Street", "555-0102", true),
		holder("sample-feed", "Alder Feed and Seed", "Business", "Mill Lane", "555-0110", false),
		holder("sample-dee", "Dee", "Household", "Blue house, Mill Lane", "555-0125", false),
	}); err != nil {
		return err
	}
	item := func(i int, name string, count float64, unit, cat, holder, terms string, low float64, days int, note string) map[string]any {
		m := map[string]any{"id": fmt.Sprintf("sample-%02d", i), "name": name, "count": count, "unit": unit, "cat": cat, "holder": holder, "terms": terms, "low": low, "note": note, "time": ms(time.Duration(i) * 7 * h), "sample": true}
		if days != 0 {
			m["expires"] = now.Add(time.Duration(days) * d).UnixMilli()
		}
		return m
	}
	if err := s.demoData("supplies", "items", []map[string]any{
		item(1, "Drinking water", 220, "litres", "Water", "sample-hall", "emergency", 100, 0, "Blue barrels, on the left"),
		item(2, "Water filters", 6, "", "Water", "sample-hall", "ask", 4, 0, ""),
		item(3, "Rice", 85, "kg", "Food", "sample-feed", "trade", 20, 300, ""),
		item(4, "Tinned beans", 140, "tins", "Food", "sample-hall", "free", 50, 700, ""),
		item(5, "Bandages", 12, "", "Medical", "sample-clinic", "ask", 40, 0, "More on order"),
		item(6, "Oral rehydration salts", 60, "packs", "Medical", "sample-clinic", "ask", 20, 20, ""),
		item(7, "Blankets", 35, "", "Warmth and shelter", "sample-hall", "free", 10, 0, ""),
		item(8, "Tarps", 9, "", "Warmth and shelter", "sample-dee", "ask", 0, 0, ""),
		item(9, "AA batteries", 48, "", "Power and light", "sample-hall", "ask", 60, 0, ""),
		item(10, "Hand-crank radios", 3, "", "Radio", "", "ask", 2, 0, "Lent out by the library"),
		item(11, "Soap", 70, "bars", "Hygiene", "sample-hall", "free", 20, 0, ""),
		item(12, "Firewood", 4, "cords", "Fuel", "sample-dee", "trade", 0, 0, "Seasoned oak"),
	}); err != nil {
		return err
	}
	part := func(need float64, unit, name string) map[string]any {
		return map[string]any{"need": need, "unit": unit, "name": name}
	}
	if err := s.demoData("supplies", "kits", []map[string]any{
		{"id": "sample-k1", "name": "Family of four, three days", "purpose": "For anyone who has to leave home in a hurry", "ready": 5, "holder": "sample-hall", "time": ms(4 * d), "sample": true,
			"contents": []map[string]any{part(36, "litres", "Drinking water"), part(12, "tins", "Tinned beans"), part(3, "kg", "Rice"), part(4, "", "Blankets"), part(2, "bars", "Soap"), part(4, "", "AA batteries")}},
		{"id": "sample-k2", "name": "First aid bag", "purpose": "One for each team that goes out", "ready": 0, "holder": "sample-clinic", "time": ms(3 * d), "sample": true,
			"contents": []map[string]any{part(10, "", "Bandages"), part(4, "packs", "Oral rehydration salts"), part(1, "", "Scissors"), part(1, "bars", "Soap")}},
	}); err != nil {
		return err
	}
	ask := func(i int, item string, count float64, unit, when, who, place, contact, why string, pledges ...map[string]any) map[string]any {
		if pledges == nil {
			pledges = []map[string]any{}
		}
		return map[string]any{"id": fmt.Sprintf("sample-r%d", i), "item": item, "count": count, "unit": unit, "when": when, "who": who, "place": place, "contact": contact, "why": why,
			"time": ms(time.Duration(i) * 9 * h), "ends": now.Add(20 * d).UnixMilli(), "pledges": pledges, "sample": true}
	}
	if err := s.demoData("supplies", "requests", []map[string]any{
		ask(1, "Insulin cool bag", 1, "", "now", "Cedar Hollow Clinic", "12 Main Street", "555-0100", "Ours has split"),
		ask(2, "Firewood", 2, "cords", "soon", "Cedar Hollow School", "North Road", "555-0102", "The boiler is out until spring", map[string]any{"who": "Dee", "contact": "555-0125", "count": 1, "time": ms(6 * h)}),
		ask(3, "Children's boots", 6, "pairs", "whenever", "Marisol", "Near the school", "555-0120", "Any size"),
	}); err != nil {
		return err
	}
	deal := func(i int, kind, cat, title, details, price, swap, amount, place, contact, name, state string) map[string]any {
		return map[string]any{"id": fmt.Sprintf("sample-%02d", i), "kind": kind, "cat": cat, "title": title, "details": details, "price": price, "swap": swap, "amount": amount, "place": place, "contact": contact, "name": name, "state": state,
			"time": ms(time.Duration(i) * 11 * h), "ends": now.Add(25 * d).UnixMilli(), "sample": true}
	}
	if err := s.demoData("market", "listings", []map[string]any{
		deal(1, "sell", "Transport", "Cargo bicycle with trailer", "Rebuilt last month. New brakes, old paint.", "240, or make an offer", "Chainsaw or a good axe", "", "Behind the bakery", "555-0111", "Okafor Bicycle Repair", "open"),
		deal(2, "trade", "Food and plants", "Eggs, a dozen a week", "Six hens, more eggs than we can eat.", "", "Vegetables, flour or honey", "A dozen a week", "South farms", "555-0130", "Sam O.", "open"),
		deal(3, "want", "Tools", "Chainsaw, working or not", "I can repair it.", "Up to 80, or firewood", "", "", "Mill Lane", "555-0125", "Dee", "open"),
		deal(4, "free", "Children", "Cot and mattress", "Clean and sturdy. Bring someone to help carry.", "", "", "", "4 Main Street", "555-0112", "Ines", "held"),
		deal(5, "lend", "Tools", "Post-hole digger", "Bring it back clean.", "", "", "Up to three days", "Ridge Road", "555-0113", "Lindqvist Carpentry", "open"),
		deal(6, "sell", "Food and plants", "Honey", "This summer's, mostly clover.", "6 a jar", "Jars with lids", "20 jars", "Mill Lane", "555-0110", "Alder Feed and Seed", "open"),
	}); err != nil {
		return err
	}

	event := func(i int, cat, title, details, place, host, contact string, in int, start, end, repeat string, more map[string]any) map[string]any {
		m := map[string]any{"id": fmt.Sprintf("sample-%02d", i), "sample": true, "cat": cat, "title": title, "details": details, "place": place, "host": host, "contact": contact, "name": host,
			"cost": "", "bring": "", "date": now.AddDate(0, 0, in).Format("2006-01-02"), "start": start, "end": end, "repeat": repeat, "days": []int{}, "rsvp": true, "room": 0, "list": "all",
			"time": now.Add(-time.Duration(i) * 7 * time.Hour).UnixMilli(), "changed": now.Add(-time.Duration(i) * 7 * time.Hour).UnixMilli()}
		for k, v := range more {
			m[k] = v
		}
		return m
	}
	monday := (8 - int(now.Weekday())) % 7
	if err := s.demoData("calendar", "events", []map[string]any{
		event(1, "Meeting", "Town meeting", "On the table this month:\n\n- Repairs to the school roof\n- Who looks after the mill race\n- Anything you bring along", "Town Hall", "Town Hall", "555-0102", monday, "19:00", "20:30", "week", nil),
		event(2, "Class", "Solar for beginners", "Work out what you need, and wire a small panel to a battery.", "School, North Road", "Theo Brandt", "Meshtastic: Theo, on the Valley channel", 3, "14:00", "16:00", "", map[string]any{"room": 8, "bring": "Gloves", "cost": "Free"}),
		event(3, "Market", "Swap table", "Bring what you no longer need and take what you do.", "Behind the bakery", "Hollow Bakery", "", 5, "09:00", "12:00", "2week", nil),
		event(4, "Gathering", "Shared supper", "One long table. Everyone brings a dish.", "Town Hall", "Ines and Dee", "Leave a note at the bakery", 1, "18:00", "", "", map[string]any{"bring": "A dish to share"}),
		event(5, "Volunteering", "Trail clearing on the north ridge", "We walk up together and clear what the storm brought down.", "North end car park", "Priya Nair", "Meet at the library steps, noon on Sundays", 9, "08:30", "", "", map[string]any{"bring": "Boots, lunch and a saw if you have one"}),
	}); err != nil {
		return err
	}

	var seal bytes.Buffer
	if err := png.Encode(&seal, drawSeal()); err != nil {
		return err
	}
	const logo = "logo-sample.png"
	if err := os.MkdirAll(filepath.Join(s.opt.DataDir, "branding"), 0o755); err != nil {
		return err
	}
	if err := store.WriteFile(filepath.Join(s.opt.DataDir, "branding", logo), seal.Bytes(), 0o644); err != nil {
		return err
	}
	rec.Sample = Branding{
		Tagline: "A sample town, for trying things out", Colour: "#23405c", Logo: logo,
		About: "Cedar Hollow is a made-up town of about 900 people, used to show what an outpost can do.\n\n**Town meetings** are on the first Monday of the month at the town hall.",
		Contacts: []Contact{
			{"Cedar Hollow Clinic", "555-0100", "Walk-in care, Monday to Saturday"}, {"Fire and rescue", "555-0101", "Day and night"},
			{"Town Hall", "555-0102", "1 Main Street"}, {"Emergency radio", "Channel 16", "Someone is always listening"},
			{"Water office", "water@cedarhollow.example", "Reports of leaks and low pressure"},
		},
	}
	for _, p := range []string{"calendar", "directory", "games", "jobs", "market", "supplies"} {
		if !c.Plugins[p] {
			rec.Enabled[p] = true
		}
	}
	if err := keep(); err != nil {
		return err
	}
	return s.update(func(c *Config) error {
		c.Name, c.Branding = demoName, rec.Sample
		next := map[string]bool{"calendar": true, "directory": true, "games": true, "jobs": true, "market": true, "supplies": true}
		for k, v := range c.Plugins {
			if v {
				next[k] = true
			}
		}
		c.Plugins = next
		return nil
	})
}

// demoData puts sample entries next to whatever a plugin already holds. With
// nothing to add, it takes the samples out.
func (s *Server) demoData(plugin, key string, add []map[string]any) error {
	file := filepath.Join(s.opt.DataDir, "plugin-data", plugin+".json")
	data := map[string]json.RawMessage{}
	b, err := os.ReadFile(file)
	if os.IsNotExist(err) && add == nil {
		return nil
	}
	if err == nil {
		err = json.Unmarshal(b, &data)
	} else if os.IsNotExist(err) {
		err = nil
	}
	if err != nil {
		return err
	}
	var list []map[string]any
	if data[key] != nil {
		if err := json.Unmarshal(data[key], &list); err != nil {
			return err
		}
	}
	kept := []map[string]any{}
	for _, x := range list {
		if x["sample"] != true {
			kept = append(kept, x)
		}
	}
	if data[key], err = json.Marshal(append(kept, add...)); err != nil {
		return err
	}
	if b, err = json.Marshal(data); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	return store.WriteFile(file, b, 0o644)
}

func (s *Server) RemoveDemo() error {
	b, err := os.ReadFile(s.demoFile())
	if os.IsNotExist(err) {
		return errors.New("there is no sample content here")
	} else if err != nil {
		return err
	}
	var rec demoRecord
	if err := json.Unmarshal(b, &rec); err != nil {
		return err
	}
	for _, id := range rec.IDs {
		if err := s.moderateItem(id, store.Remove); err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
		}
	}
	for _, x := range [][2]string{{"calendar", "events"}, {"directory", "entries"}, {"jobs", "jobs"}, {"market", "listings"}, {"supplies", "items"}, {"supplies", "holders"}, {"supplies", "kits"}, {"supplies", "requests"}} {
		if err := s.demoData(x[0], x[1], nil); err != nil {
			return err
		}
	}
	err = s.update(func(c *Config) error {
		// Anything changed since then is the operator's own.
		if c.Name == demoName {
			c.Name = rec.Name
		}
		if reflect.DeepEqual(c.Branding, rec.Sample) {
			c.Branding = rec.Branding
		}
		next := map[string]bool{}
		for k, v := range c.Plugins {
			if v && !rec.Enabled[k] {
				next[k] = true
			}
		}
		c.Plugins = next
		return nil
	})
	if err != nil {
		return err
	}
	if s.config().Branding.Logo != rec.Sample.Logo {
		os.Remove(filepath.Join(s.opt.DataDir, "branding", rec.Sample.Logo))
	}
	return os.Remove(s.demoFile())
}

// The sample pictures are drawn here, so none have to be shipped.

type canvas struct{ *image.NRGBA }

func newCanvas(w, h int, c color.NRGBA) canvas {
	m := canvas{image.NewNRGBA(image.Rect(0, 0, w, h))}
	for i := 0; i < len(m.Pix); i += 4 {
		m.Pix[i], m.Pix[i+1], m.Pix[i+2], m.Pix[i+3] = c.R, c.G, c.B, c.A
	}
	return m
}

func rgb(v uint32) color.NRGBA {
	return color.NRGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), 255}
}

func (m canvas) dot(x, y, r float64, c color.NRGBA) {
	for j := int(y - r); j <= int(y+r)+1; j++ {
		for i := int(x - r); i <= int(x+r)+1; i++ {
			if math.Hypot(float64(i)-x, float64(j)-y) <= r && (image.Point{X: i, Y: j}).In(m.Rect) {
				m.SetNRGBA(i, j, c)
			}
		}
	}
}

func (m canvas) line(w float64, c color.NRGBA, p ...float64) {
	for i := 0; i+3 < len(p); i += 2 {
		n := math.Max(1, math.Hypot(p[i+2]-p[i], p[i+3]-p[i+1])/math.Max(1, w/4))
		for t := 0.0; t <= n; t++ {
			m.dot(p[i]+(p[i+2]-p[i])*t/n, p[i+1]+(p[i+3]-p[i+1])*t/n, w/2, c)
		}
	}
}

func (m canvas) box(x, y, w, h int, c color.NRGBA) {
	for j := y; j < y+h; j++ {
		for i := x; i < x+w; i++ {
			m.SetNRGBA(i, j, c)
		}
	}
}

func drawMap() image.Image {
	m := newCanvas(2400, 1600, rgb(0xf1ead6))
	r := rand.New(rand.NewSource(4))
	for range 260 { // woods
		x, y := r.Float64()*2400, r.Float64()*420
		m.dot(x, y, 16+r.Float64()*14, rgb(0xb9cda5))
	}
	var river []float64
	for x := 0.0; x <= 2400; x += 40 {
		river = append(river, x, 1080+130*math.Sin(x/360)+40*math.Sin(x/130))
	}
	m.line(74, rgb(0x9cc3d6), river...)
	road := rgb(0x7d6f5c)
	m.line(20, road, 120, 720, 700, 690, 1300, 740, 2300, 640)
	m.line(20, road, 1000, 80, 1020, 720, 960, 1540)
	m.line(12, road, 1700, 690, 1760, 300, 2080, 160)
	m.line(12, road, 420, 705, 380, 1180, 640, 1480)
	for range 70 { // houses along the roads
		x := 200 + r.Float64()*2000
		y := 700 + float64(r.Intn(2)*2-1)*(50+r.Float64()*70)
		m.box(int(x), int(y), 34, 26, rgb(0x5b5146))
	}
	for _, p := range [][3]float64{{900, 330, 0x2b72b8}, {470, 1010, 0x2b72b8}, {2060, 210, 0x2b72b8}, {1240, 640, 0xc23b2e}, {840, 430, 0xe0a91b}} {
		m.dot(p[0], p[1], 40, rgb(0xffffff))
		m.dot(p[0], p[1], 31, rgb(uint32(p[2])))
	}
	return m
}

func drawValley() image.Image {
	const w, h = 1600, 1000
	m := newCanvas(w, h, rgb(0))
	mix := func(a, b color.NRGBA, t float64) color.NRGBA {
		f := func(x, y uint8) uint8 { return uint8(float64(x) + (float64(y)-float64(x))*t) }
		return color.NRGBA{f(a.R, b.R), f(a.G, b.G), f(a.B, b.B), 255}
	}
	for y := range h {
		c := mix(rgb(0x2b3a67), rgb(0xf6b26b), math.Min(1, float64(y)/620))
		for x := range w {
			m.SetNRGBA(x, y, c)
		}
	}
	m.dot(1130, 500, 62, rgb(0xffe9b8))
	for i, c := range []uint32{0x7d7596, 0x5a5a7c, 0x3b4660, 0x223145, 0x131f2c} {
		k := float64(i)
		for x := range w {
			v := float64(x)
			top := 470 + k*95 + 70*math.Sin(v/(260-k*20)+k*2.1) + 26*math.Sin(v/61+k) + 7*math.Sin(v/17+k*3)
			for y := int(top); y < h; y++ {
				m.SetNRGBA(x, y, rgb(c))
			}
		}
	}
	return m
}

// drawWiring has a transparent background and dark lines, like many diagrams.
func drawWiring() image.Image {
	m := newCanvas(1800, 700, color.NRGBA{})
	ink := rgb(0x1c1c1c)
	frame := func(x, y, w, h float64) { m.line(9, ink, x, y, x+w, y, x+w, y+h, x, y+h, x, y) }
	frame(80, 180, 330, 340)
	for i := 1.0; i < 4; i++ {
		m.line(5, ink, 80+82*i, 180, 80+82*i, 520)
		m.line(5, ink, 80, 180+85*i, 410, 180+85*i)
	}
	frame(620, 230, 240, 240)
	m.dot(740, 350, 46, rgb(0x2f8f5b))
	frame(1080, 250, 260, 200)
	m.box(1130, 215, 40, 34, ink)
	m.box(1250, 215, 40, 34, ink)
	m.dot(1620, 350, 95, ink)
	m.dot(1620, 350, 84, rgb(0xffd866))
	for i, c := range []uint32{0xc23b2e, 0x1c1c1c} {
		y := 310 + float64(i)*80
		m.line(8, rgb(c), 410, y, 620, y)
		m.line(8, rgb(c), 860, y, 1080, y)
		m.line(8, rgb(c), 1340, y, 1535, y)
	}
	return m
}

func drawSeal() image.Image {
	const n, k = 512, 3 // drawn larger, then averaged for smooth edges
	big := newCanvas(n*k, n*k, color.NRGBA{255, 255, 255, 0})
	c := float64(n*k) / 2
	big.dot(c, c, c-4, rgb(0x23405c))
	big.dot(c, c, c-54, rgb(0xf3ead2))
	big.dot(c, c, c-78, rgb(0x23405c))
	big.dot(c, c, c-96, rgb(0xcfe0e6))
	r := c - 96
	inside := func(x, y float64) bool { return math.Hypot(x-c, y-c) < r }
	peak := func(px, py, slope float64, col uint32) {
		for y := py; y < c*2; y++ {
			for x := px - (y-py)*slope; x < px+(y-py)*slope; x++ {
				if inside(x, y) {
					big.SetNRGBA(int(x), int(y), rgb(col))
				}
			}
		}
	}
	peak(c-270, 520, .95, 0x7f9aa6)
	peak(c+280, 460, .9, 0x6a8794)
	for y := 1000.0; y < c*2; y++ {
		for x := 0.0; x < c*2; x++ {
			if inside(x, y) {
				big.SetNRGBA(int(x), int(y), rgb(0x3f6b4c))
			}
		}
	}
	for i := 0.0; i < 3; i++ { // a cedar
		for y := 330 + i*190; y < 330+i*190+300; y++ {
			half := (y - 330 - i*190) * (.62 + i*.12)
			big.line(1, rgb(0x1f4a35), c-half, y, c+half, y)
		}
	}
	big.box(int(c)-38, 1000, 76, 190, rgb(0x6b4a2f))
	out := image.NewNRGBA(image.Rect(0, 0, n, n))
	for y := range n {
		for x := range n {
			var s [3]int
			a := 0
			for j := range k {
				for i := range k {
					p := big.NRGBAAt(x*k+i, y*k+j)
					s[0] += int(p.R) * int(p.A)
					s[1] += int(p.G) * int(p.A)
					s[2] += int(p.B) * int(p.A)
					a += int(p.A)
				}
			}
			if a > 0 {
				out.SetNRGBA(x, y, color.NRGBA{uint8(s[0] / a), uint8(s[1] / a), uint8(s[2] / a), uint8(a / (k * k))})
			}
		}
	}
	return out
}

// samples lists what the demo added, so that made-up places and notices never
// travel to other outposts.
func (s *Server) samples() map[string]bool {
	out := map[string]bool{}
	var rec demoRecord
	if b, err := os.ReadFile(s.demoFile()); err == nil && json.Unmarshal(b, &rec) == nil {
		for _, id := range rec.IDs {
			out[id] = true
		}
	}
	return out
}
