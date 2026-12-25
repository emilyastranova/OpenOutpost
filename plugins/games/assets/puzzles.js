// Makes the puzzles. The same date gives everyone the same puzzle, on every
// outpost, with no connection. Used by the page and by the printed sheet.
var Puzzles = (function () {
  "use strict";
  var WORDS = ("about above actor admit adopt adult after again agent agree ahead alarm album alert alike alive allow alone along alter amber amuse angle angry ankle apart apple apron arena argue arise armor arrow aside asset attic audio avoid awake award aware bacon badge baker basic basin beach beard beast begin below bench berry birch birth blade blame blank blast blaze blend bless blind block bloom board boast bonus boost booth bored bound brain brand brave bread break brick bride brief bring brisk broad broom brown brush build bunch cabin cable camel candy canoe cargo carry carve catch cause cedar chain chair chalk charm chart chase cheap check cheek cheer chess chest chief child chili chill choir civic claim clamp clash clean clear clerk click cliff climb clock close cloth cloud clown coach coast cocoa color comet coral couch count court cover crane crash crate cream creek crisp cross crowd crown crumb crust curve cycle daily dairy daisy dance delay depth diary diver dodge donor doubt dough dozen draft drain drama dream dress drift drill drink drive eager eagle early earth easel eight elbow elder elect empty enjoy enter equal error essay event every exact exist extra fable faith false fancy feast fence ferry fever fiber field fifth fight final first flame flash fleet flint float flock flood floor flour fluid flute focus force forge forum found frame fresh front frost fruit fudge funny gauge ghost giant given glass gleam globe glory glove goose grace grade grain grand grape graph grass gravy great green greet grill grind group grove guard guess guest guide habit happy harsh hatch haven hazel heart heavy hedge hello hinge hobby honey honor horse hotel house human humor hurry ideal image index inner input ivory jelly jewel joint jolly judge juice jumbo kayak kiosk knife knock label ladle large laser later laugh layer learn lemon level light lilac limit linen liver local lodge logic loose lucky lunar lunch magic maple march marsh match mayor meadow medal melon mercy merry metal meter minor model money month moose moral motor mound mount mouse mouth movie music naval nerve never night noble noise north novel nurse ocean olive onion opera orbit order other otter ounce outer owner paint panel paper party pasta patch pause peace peach pearl pedal penny phone photo piano piece pilot pitch pizza place plain plane plant plate plaza point polar porch pouch pound power press price pride prize proof proud pulse pupil puppy purse quail queen quest quick quiet quilt radar radio raise ranch range rapid raven reach ready relax reply ridge rifle right rinse river roast robin robot rocky roost rough round route royal rural salad salsa sauce scale scarf scene scent scout seize sense serve seven shade shape share sharp sheep sheet shelf shell shift shine shirt shore short shout shrub sight silly since sixth skate skill slate sleep slice slide slope small smart smile smoke snack snail solar solid solve sound south space spade spark spice spoon sport spray squad stack stage stair stamp stand start steam steel steep stick still stone stool storm story stove straw strip sugar sunny swamp sweet swift swing sword syrup table teach tempo thank thick thing third thorn three throw thumb tiger timer title toast today token tooth topic torch total touch tower track trade trail train treat trend trial tribe trout truck trunk trust truth tulip twice twist uncle under union upper urban usual valid value valve vapor vault verse video visit vital vivid voice wagon waist watch water weave wedge whale wheat wheel while white whole width wince windy witty woods world worth wrist write yacht yeast young youth zebra").split(" ").filter(function (w) { return w.length === 5; });
  var CLUES = "ANCHOR|Holds a boat in place;ANT|Tiny worker in a hill;APPLE|Fruit pressed for cider;APRON|Worn while cooking;ASH|What a fire leaves behind;ATLAS|Book of maps;AXE|It splits logs;BADGER|Striped digger;BARN|Shelter for hay and horses;BASIL|Herb for pesto;BATTERY|Stores a charge;BEACON|Light that guides ships;BEAN|It may be runner or broad;BEE|Honey maker;BERRY|Bush fruit;BLANKET|Warm cover for a bed;BOAT|It floats with a crew;BOOT|Sturdy footwear;BRANCH|Limb of a tree;BREAD|It rises before baking;BRIDGE|Way over a river;BROOM|It sweeps;BUCKET|Pail;BUTTER|Churned cream;CABIN|Small house in the woods;CANDLE|Wax light with a wick;CANOE|Paddled boat;CARROT|Orange root;CAVE|Home for bats;CEDAR|Fragrant wood for chests;CHAIN|Linked metal;CHALK|It writes on a blackboard;CHESS|Game with kings and queens;CHIMNEY|Way out for smoke;CLOCK|It has hands but no feet;CLOUD|Rain carrier;COAL|Fuel from a mine;COMPASS|It always points north;CORN|It grows on the cob;CREEK|Small stream;CROW|Clever black bird;DAWN|First light;DEER|Animal with antlers;DESERT|Dry, sandy region;DITCH|Trench by a road;DUCK|Quacker;EAGLE|Bird with keen sight;EARTH|Third planet;ECHO|Sound that comes back;EGG|It is laid and cracked;EMBER|Glowing bit of a fire;ENGINE|It is under the hood;FARM|Place for crops;FEATHER|Light part of a bird;FENCE|It keeps the cows in;FERN|Shade plant with fronds;FERRY|Boat that goes back and forth;FIELD|Open land;FLINT|Stone that sparks;FLOUR|Milled wheat;FOG|Ground-level cloud;FOX|Sly animal;FROG|Pond jumper;FROST|Ice on a window;GARDEN|Place to grow vegetables;GARLIC|Pungent bulb;GATE|Way through a fence;GOAT|Animal that eats almost anything;GRAPE|Fruit on a vine;GRAVEL|Small stones on a drive;HAMMER|It drives nails;HARBOR|Safe place for ships;HARVEST|Autumn gathering;HAWK|Bird of prey;HERON|Long-legged wader;HILL|Smaller than a mountain;HINGE|A door turns on it;HONEY|Sweet stuff from a hive;HORSE|It can trot and gallop;ICE|Frozen water;IRON|Metal that rusts;ISLAND|Land with water all around;IVY|Climbing plant;JAM|Fruit spread;KETTLE|It whistles when ready;KEY|It opens a lock;KITE|Wind-powered toy;KNIFE|Cutting tool;KNOT|A sailor ties it;LADDER|It has rungs;LAKE|Inland water;LAMP|Reading light;LANTERN|Light with a handle;LEAF|It falls in autumn;LEMON|Sour yellow fruit;LETTER|It goes in an envelope;MAP|Hiker's helper;MAPLE|Tree tapped for syrup;MARKET|Place to buy and sell;MEADOW|Grassy field with flowers;MILK|Drink from a cow;MILL|Where grain is ground;MOON|It causes the tides;MOSS|Soft green growth on stones;MOUNTAIN|Something to climb;NEEDLE|It has an eye but cannot see;NEST|Home of twigs;NIGHT|When owls are awake;NORTH|Way to the pole star;OAK|Tree from an acorn;OAR|It moves a rowboat;OATS|Porridge grain;ONION|It makes cooks cry;ORCHARD|Rows of fruit trees;OTTER|Playful river animal;OVEN|Place for baking;OWL|Bird that hoots;PADDLE|Kayaker's need;PATH|Way through the woods;PEAR|Fruit with a narrow top;PEPPER|Salt's partner;PIANO|It has 88 keys;PINE|Tree with needles;PLOUGH|It turns the soil;POND|Small body of water;POTATO|It can be baked, mashed or fried;QUILT|Patchwork cover;RABBIT|Long-eared hopper;RADIO|It brings news without wires;RAFT|Flat boat of logs;RAIN|It falls in drops;RAINBOW|Arc of colours;RAKE|Leaf gatherer;RAVEN|Large black bird;RICE|Paddy crop;RIVER|It runs but never walks;ROOF|Top of a house;ROPE|It may be tied or climbed;ROSE|Flower with thorns;SADDLE|Seat on a horse;SAIL|It catches the wind;SALT|It keeps fish from spoiling;SAW|Toothed tool;SEED|It starts a plant;SHEEP|Wool giver;SHOVEL|Snow mover;SNOW|White winter cover;SOAP|It makes a lather;SOUP|Meal eaten with a spoon;SPIDER|Web maker;SPOON|Stirrer;SPRING|Season after winter;STAR|Night light;STONE|It may be skipped on water;STORM|Thunder and wind;STOVE|Kitchen heater;STRAW|Scarecrow filling;SUGAR|Sweetener;SUMMER|Warm season;SUN|Centre of the solar system;SWAN|Graceful white bird;TABLE|It has legs but cannot walk;TEA|It steeps in a pot;TENT|Camper's shelter;THREAD|It goes through a needle;TIDE|It comes in and goes out;TOMATO|Fruit in ketchup;TORCH|Hand-held light;TOWER|Tall building;TRACTOR|Farm vehicle;TRAIL|Marked way for hikers;TRAIN|It runs on rails;TROUT|Speckled fish;TURNIP|White and purple root;UMBRELLA|Useful in a shower;VALLEY|Low land between hills;VILLAGE|Smaller than a town;VINE|Climbing plant with grapes;VIOLIN|Instrument with a bow;WAGON|Four-wheeled cart;WALNUT|Wrinkly nut;WATER|Two parts hydrogen, one part oxygen;WAVE|Surfer's need;WELL|Deep source of water;WHEAT|Bread grain;WHEEL|Round invention;WHISTLE|Referee's need;WILLOW|Weeping tree;WIND|It turns a turbine;WINDOW|It has panes;WINTER|Season of short days;WOLF|Pack animal;WOOL|Yarn material;YEAST|It makes dough rise".split(";").map(function (x) { return x.split("|"); });

  function random(seed) { // the same numbers for the same words
    var h = 2166136261, i;
    for (i = 0; i < seed.length; i++) { h ^= seed.charCodeAt(i); h = Math.imul(h, 16777619); }
    return function () { h = (h + 0x6D2B79F5) | 0; var t = Math.imul(h ^ (h >>> 15), 1 | h); t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t; return ((t ^ (t >>> 14)) >>> 0) / 4294967296; };
  }
  function shuffle(list, r) { var l = list.slice(), i, j, t; for (i = l.length - 1; i > 0; i--) { j = Math.floor(r() * (i + 1)); t = l[i]; l[i] = l[j]; l[j] = t; } return l; }
  function number(date) { return Math.floor(Date.parse(date + "T00:00:00Z") / 86400000); }

  // Every word comes up once before any comes back.
  function word(date) { var n = number(date), round = Math.floor(n / WORDS.length); return shuffle(WORDS, random("word" + round))[((n % WORDS.length) + WORDS.length) % WORDS.length]; }
  function score(guess, answer) { // 2 right place, 1 elsewhere, 0 not there
    var out = [0, 0, 0, 0, 0], left = {}, i;
    for (i = 0; i < 5; i++) if (guess[i] === answer[i]) out[i] = 2; else left[answer[i]] = (left[answer[i]] || 0) + 1;
    for (i = 0; i < 5; i++) if (!out[i] && left[guess[i]]) { out[i] = 1; left[guess[i]]--; }
    return out;
  }

  function crossword(seed) {
    var SIZE = 13, best = null, r = random("cross" + seed);
    for (var go = 0; go < 6; go++) {
      var grid = {}, placed = [], list = shuffle(CLUES, r).slice(0, 48).sort(function (a, b) { return b[0].length - a[0].length; }), at = function (x, y) { return grid[x + "," + y]; }, crossed = 0;
      var fits = function (w, x, y, down) {
        var dx = down ? 0 : 1, dy = down ? 1 : 0, n = 0;
        if (x < 0 || y < 0 || x + dx * (w.length - 1) >= SIZE || y + dy * (w.length - 1) >= SIZE || at(x - dx, y - dy) || at(x + dx * w.length, y + dy * w.length)) return 0;
        for (var i = 0; i < w.length; i++) { var X = x + dx * i, Y = y + dy * i, c = at(X, Y); if (c) { if (c !== w[i]) return 0; n++; } else if (at(X + dy, Y + dx) || at(X - dy, Y - dx)) return 0; }
        return n;
      };
      var put = function (c, x, y, down) { for (var i = 0; i < c[0].length; i++) grid[(x + (down ? 0 : i)) + "," + (y + (down ? i : 0))] = c[0][i]; placed.push({ word: c[0], clue: c[1], x: x, y: y, down: down }); };
      put(list[0], Math.floor((SIZE - list[0][0].length) / 2), 6, false);
      for (var pass = 0; pass < 2; pass++) list.slice(1).forEach(function (c) {
        if (placed.length >= 16 || placed.some(function (p) { return p.word === c[0]; })) return;
        var top = null;
        for (var y = 0; y < SIZE; y++) for (var x = 0; x < SIZE; x++) for (var d = 0; d < 2; d++) { var n = fits(c[0], x, y, !!d); if (n && (!top || n > top.n)) top = { n: n, x: x, y: y, d: !!d }; }
        if (top) { put(c, top.x, top.y, top.d); crossed += top.n; }
      });
      if (!best || placed.length * 2 + crossed > best.value) best = { value: placed.length * 2 + crossed, placed: placed, grid: grid };
    }
    var xs = best.placed.map(function (p) { return p.x; }), ys = best.placed.map(function (p) { return p.y; }), x0 = Math.min.apply(null, xs), y0 = Math.min.apply(null, ys), w = 0, h = 0, cells = {}, n = 0;
    best.placed.forEach(function (p) { p.x -= x0; p.y -= y0; w = Math.max(w, p.x + (p.down ? 1 : p.word.length)); h = Math.max(h, p.y + (p.down ? p.word.length : 1)); });
    best.placed.sort(function (a, b) { return a.y - b.y || a.x - b.x; }).forEach(function (p) {
      var k = p.x + "," + p.y; if (!cells[k] || !cells[k].n) { n++; cells[k] = cells[k] || {}; cells[k].n = n; } p.n = cells[k].n;
      for (var i = 0; i < p.word.length; i++) { var q = (p.x + (p.down ? 0 : i)) + "," + (p.y + (p.down ? i : 0)); cells[q] = cells[q] || {}; cells[q].letter = p.word[i]; }
    });
    return { w: w, h: h, cells: cells, words: best.placed };
  }

  // Counts solutions, up to a limit. Boards are 81 numbers, with 0 for empty.
  function solutions(b, limit) {
    var rows = [], cols = [], boxes = [], i, count = 0, solved = null;
    for (i = 0; i < 9; i++) rows[i] = cols[i] = boxes[i] = 0;
    for (i = 0; i < 81; i++) if (b[i]) { var m = 1 << b[i]; rows[(i / 9) | 0] |= m; cols[i % 9] |= m; boxes[((i / 27) | 0) * 3 + ((i % 9) / 3 | 0)] |= m; }
    (function go() {
      var best = -1, few = 10, free = 0, i, n;
      for (i = 0; i < 81 && few > 1; i++) if (!b[i]) {
        var used = rows[(i / 9) | 0] | cols[i % 9] | boxes[((i / 27) | 0) * 3 + ((i % 9) / 3 | 0)], c = 0;
        for (n = 1; n < 10; n++) if (!(used >> n & 1)) c++;
        if (c < few) { few = c; best = i; free = used; }
      }
      if (best < 0) { count++; solved = b.slice(); return; }
      for (n = 1; n < 10 && count < limit; n++) if (!(free >> n & 1)) {
        var y = (best / 9) | 0, x = best % 9, q = ((best / 27) | 0) * 3 + (x / 3 | 0), m = 1 << n;
        b[best] = n; rows[y] |= m; cols[x] |= m; boxes[q] |= m; go(); b[best] = 0; rows[y] &= ~m; cols[x] &= ~m; boxes[q] &= ~m;
      }
    })();
    return { count: count, board: solved };
  }
  function sudoku(seed, level) {
    var r = random("sudoku" + level + seed), nums = shuffle([1, 2, 3, 4, 5, 6, 7, 8, 9], r), full = [], x, y;
    var lines = function () { var l = []; shuffle([0, 1, 2], r).forEach(function (b) { shuffle([0, 1, 2], r).forEach(function (k) { l.push(b * 3 + k); }); }); return l; }, rows = lines(), cols = lines();
    for (y = 0; y < 9; y++) for (x = 0; x < 9; x++) full.push(nums[(rows[y] * 3 + Math.floor(rows[y] / 3) + cols[x]) % 9]);
    var puzzle = full.slice(), left = 81, want = level === "hard" ? 28 : level === "medium" ? 34 : 42;
    shuffle(full.map(function (_, i) { return i; }), r).forEach(function (i) { if (left <= want) return; var v = puzzle[i]; puzzle[i] = 0; if (solutions(puzzle.slice(), 2).count !== 1) puzzle[i] = v; else left--; });
    return { puzzle: puzzle, answer: full };
  }
  return { word: word, score: score, crossword: crossword, sudoku: sudoku, solutions: solutions, words: WORDS, clues: CLUES };
})();
