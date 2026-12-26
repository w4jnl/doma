# Changelog

User-facing changes per release, newest first. `scripts/release.sh` refuses to tag a version
that has no section here and uses the section as the GitHub release notes, so every release
updates this file first. Dates are the tag dates.

## Unreleased

## 0.10.0 (2026-12-26)

- **A list of your own no longer offers a home.** Editing a row on a *Just me* list on the
  phone showed the Home button, but such a row is never sent to the rest of the family, so
  clearing it marked the item as there on your phone and not on theirs. The button is now on
  the family's lists only.

- **All items shows only what you have met.** A name someone typed on a list of their own, and
  nowhere else, no longer appears in All items for the rest of the family, on the phone or in
  the browser. It appears once it is on a list you can see or kept at a home. The name is
  still part of the household's items and of an export.

- **The guest's Clear asks in place too**, as the member's does, with or without script.

- **A phone no longer empties itself over a wrong clock.** The iPhone app took any refusal to
  sign in as "this phone was removed" and dropped that family's lists and its unsent changes.
  Now it does so only when doma says the phone was removed. A date and time more than five
  minutes off shows "This phone's date and time look wrong. Check them in Settings." and
  everything stays; so does everything when something in front of doma answers in its place.
- **The phone asks before it signs a browser in.** A browser's code, scanned, pasted or opened
  from a link, now shows "Sign in a browser on … as …?" with one button; nothing happens
  before the button, and nothing while doma is locked.
- **"Open in doma" on the invite page works on a new phone.** The app reads the invite's
  address from the link, asks your name on a first join, and says so when the invite cannot
  be used, instead of staying on Scan without a word.
- **Edit on a row with a note no longer renames the item.** The line Edit opens with now has
  the note in brackets, as it would be typed, and Done on an untouched line changes nothing.
- **A very long number no longer stops the app.** A run of digits too long to be a quantity is
  part of the item's name, and a huge quantity from elsewhere is shown instead of crashing
  the list for the whole household.
- **Dragging a row right after striking one moves the row under your finger.**
- **A new phone gets the family's cards.** A phone that joined an established household, or
  caught up after a long time away, came up with an empty Cards tab.
- **Tidying reaches items from before a phone joined.** On a phone that started from the
  household as it stood, merging two older items did nothing, and renaming or retiring an item
  brought back the ones merged into it. They now end up as on every other phone.
- **A change doma does not take no longer lives on one phone.** When doma refuses a change, the
  phone drops it and takes the household again as doma has it. Names are held to 200
  characters and notes to 500 before they are sent; the rest of a pasted paragraph becomes
  the note.
- **Smaller repairs on the phone.** Changes made after restarting the app are never ordered
  before ones made earlier; the list and the cards no longer switch each other's refreshing
  off, and refreshing slows down while doma cannot be reached; a picture doma will never take
  is no longer sent again and again; joining a household while the app refreshes its
  households keeps it; the phone says so when it cannot open what it keeps, and never makes
  a new key over one it could not read.
- **Every page of the web client hears the household change.** A home, a trip, History and
  Family read themselves again when someone changes something elsewhere, as a list already
  did; a page whose field you are typing in waits.
- **A form that is refused keeps what you gave it.** A new list, a new home, a staple, a trip
  and a guest link came back empty after a refusal; they now come back as you left them.

- **After a restore, phones hear again.** A phone that had synced past the backup held a
  cursor ahead of the restored log and silently missed what followed. The server now says
  where its log ends and starts such a phone there. The app's part, sending again what it
  wrote after the backup, comes with the next app version.

- **One way to write from a page.** The web client and the guest view appended events in
  eight hand-written copies of the same steps; they now share one, with one strike and one
  clear between them. Nothing a person sees changes.

- **Behind Authelia, the front door is open.** The example's open router now carries `/`, which
  only sends a browser on to `/app`; before, a member who typed the bare address met the
  operator's sign-in.
- **Housekeeping.** The release tarballs carry the licence, the notice, the restore script and
  the Authelia example; `make clean` leaves the developer's `tmp/doma.toml` alone; the app's
  tests also run when the sync path, the API, the fold or the event schema change; the spec,
  the README and the security policy say what the code does (pushes carry words, three
  switches for outbound calls, twenty-one tables, the packages that exist).

- **The web client asks before what cannot be taken back.** Removing a member, a device, an
  invite or a guest link, sharing a personal list, removing a staple or a section, Arrived and
  Cancel on a trip, and Clear now ask once more in place; before, one click did it. A browser
  signed in by a phone no longer calls that phone "this browser": it says who signed it in and
  offers Sign this browser out.
- **The web client at a keyboard and on a phone.** The blank band above every page is gone. A
  row's Edit and Not needed are in sight without the pointer. Striking a row keeps the focus
  on it, Escape leaves a row being edited, and a link skips the sidebar. At phone width the
  words and the Have, Low, Out control are finger-sized and a staple's name has room.
- **The web client says what went wrong.** A refused line comes back with its reason and what
  was typed. A page whose sign-in ended goes to the sign-in instead of going quiet, a line says
  when doma cannot be reached, and a missing page is a page of doma's in your language.
- **A trip's day is the day at home.** A trip planned on the phone showed a day early in the
  browser.
- **Admin.** A lost phone can be removed from the household's page; a failed snapshot run says
  so; notices are no longer taken from the address.

- **A list of your own is said to nobody else.** A push told the other members what someone
  added to a personal list, and the number on the icon counted it; the web client offered other
  people's personal items while typing. All three now leave them out.
- **A wrong clock no longer looks like a removed phone.** The server says why it refuses a
  request (removed, clock, or something else), so the app can keep its data when only the time
  is off. The app's side comes with the next app version.
- **The invite page's Open in doma names its doma**, so the button works on a phone that has
  never joined one.
- **A browser is signed out with the phone or passkey that signed it in.** Removing a lost phone
  now also ends the browsers it vouched for.
- **Codes stay out of the log.** The request log no longer holds the code of an invite, a guest
  link or a browser's sign-in.
- **Pages and guest links write what phones may.** Everything the web client, the guest view and
  the server's own jobs put in the log is checked against the event schema; ids that arrive in
  an address are looked up first; a guest link writes at most sixty times a minute; a guest no
  longer sees who struck a row.
- **Back up now fails when it fails.** A picture that could not be read used to be left out of
  the zip without a word; the backup now stops, says so and leaves no half file. The release
  script stops when a check fails.
- **Smaller.** A page's change made right after a phone's is the later one; the admin's
  one-time code works once; a pending device invite goes when one of the person's devices is
  removed; the export no longer trips over a short list id; the first notification to a new
  device is about now, not the household's first day; logos are fetched from logo.dev's own
  addresses only.

- **The log is kept whole.** The nightly job no longer deletes events older than a year: the
  server rebuilds a list's rows and the catalog from them, and a purchase whose events were
  gone disappeared the next time its item was added. `retention.events_days` is still read and
  no longer applied.
- **One household cannot write into another.** A change that named a home, list, item, card,
  trip or flag of another household on the same doma was applied to it; it is now refused, and
  so is an event id another household's log already holds.
- **A refused change leaves nothing behind.** An event the server turned down while applying it
  used to stay in the log, where one bad item name stopped every later item change. It is now
  undone whole. Names need a visible character, a quantity stays under a million, and a change
  stamped more than a day ahead is refused.
- **The household's list stays the household's.** A member could make a shared list or card
  their own by sending its creation again; the owner is now fixed by the first one.
- **Changing the home in Edit keeps a struck row struck, and "No home" works.** A home changed
  in a row's Edit was sent as a new add, which put a struck row back on the list, and choosing
  "No home" did nothing. An edit now carries the home: an id sets it, none takes it away, and an
  edit from an older app leaves it as it was.
- **A retired item stays retired on a phone that joined later.** On a phone that started from
  the household as it stood, an item that had been retired and had another item merged into it
  came back the next time any item was named or tidied.
- **After doma is restored from a backup, phones send again what they wrote since.** A phone
  that had seen more than the restored doma holds notices it, sends its own later changes again,
  and takes everything the restored doma has from the start, so nothing written on the phone is
  lost.
- **Buttons and swipes can be read in the dark.** The main buttons (Join, Sign in the browser,
  Share the invite, Unlock) wrote white on the dark theme's light accent; they now carry the
  dark label made for it. The actions behind a swipe sit on deeper colours in the dark, so their
  white words stand out.
- **"Still there?" is answered with words.** A staple nobody has answered for shows have, low
  and out as glyph and word, each a full thumb high, under the name when the row is narrow. A
  flag's menu, the month arrows in History, Accept and Keep, Add to list and the keyboard-down
  button are a thumb high as well.
- **What cannot be taken back asks once more.** Share with the family on a list or a card, Merge
  into and Retire from a match's long-press, and Arrived on a trip now arm in place and act on
  the second tap, as Remove and Clear do.
- **A refused camera is said.** Where doma may not use the camera, Scan, Add a card and Take
  photos show one line and a button to the phone's Settings in place of a black box. Take photos
  moves to the next spot only when a picture was taken, and says so when none was.
- **The trip screen.** Arrived sits on its own ground, so rows no longer show through it. What
  you ticked as packed is kept when you leave the screen or doma, until the trip arrives or is
  cancelled. A trip with nothing to bring can be marked arrived. Cancel is also in a More menu
  on the trip, and Edit, Share and Remove in one on a card.
- **The lock covers doma as soon as it is not in front.** The app switcher shows the mark, not
  your lists, and nothing flashes on the way back. The switch and the button name what the phone
  has: Face ID, Touch ID or the passcode. On a phone with no passcode the lock cannot be
  switched on, and says why.
- **doma asks about notifications once, when you join.** It no longer asks at some later return
  to the app; the Notifications row in Settings asks too, and shows the answer as soon as it is
  given.
- **Settings says what went wrong where it went wrong,** and "Ask again after" is a choice of
  two weeks to a year in place of a stepper, written only when you pick.
- **No more blank screens.** After joining, the Lists tab says the family's lists are being
  fetched; Family says it is asking; All items says when a search finds nothing.
- **Leaving doma from a card gives the phone its brightness back.**
- **VoiceOver and larger text.** A strike and a put-back are announced; entries and staples can
  be moved up and down without a drag; chips and the mic's language code grow with the text
  size. The plus in the add bar is a button: it adds what is typed, or calls the keyboard up.
- **Slovak and Dutch read better.** Slovak addresses you as ty throughout, leaves doma
  undeclined and counts one, two to four and five differently; a few phrases the app showed in
  English are translated.

## 0.9.0 (2026-11-16)

- **The iPhone says why it asks for the local network.** When your family's doma runs on your
  network at home, iOS asks once; the question now carries doma's reason, in three languages.
- **A better looking web client.** Rows sit in cards, pages have a clear title, the add bar
  is one frame with its button, Recent is a row of chips, the flags are one three-way
  control, and the sidebar is calmer with the page in front marked by an accent edge.
- **A new version's pages look right at once.** The pages link their style sheet and scripts
  by a fingerprint of the file, so after an upgrade a browser no longer draws the new pages
  with an hour-old sheet. A list's colours are picked as dots.

- **The web pages speak Dutch and Slovak.** The family's pages, the sign-in, the invite page
  and the guest view follow the browser's language: English, Dutch or Slovak, in the app's own
  words. The admin pages stay English.

- **History and All items in the browser.** History shows a month's purchases per item, per
  home and per shopper, stepped back and forth. All items lists every item with a search and
  Rename, Merge into and Retire on each row, so a tidy-up can be done at a keyboard.

- **Lists, homes and sections are managed in the browser too.** A list can be renamed,
  recoloured, shared with the family and archived from its page. On a home's page a staple
  can be moved to a section or a new one, added straight into a section, and a section
  renamed or removed; the home and its spots can be renamed, and a spot removed.

- **A list in the browser works like one on the phone.** Suggestions appear under the add
  field as you type, with the arrow keys to pick one; Edit turns a row into a field for its
  quantity, note or name; Recent sits beside the list and a click adds an item again; and a
  change from a phone shows within a second instead of up to ten.

- **The web pages are laid out for a computer.** A sidebar lists the household's lists, Homes,
  Trip and Family, with the page beside it; a home shows its staples next to its spots and
  trips. On a narrow screen it folds into a bar. Your doma's address now opens the family's
  pages instead of the admin's; Admin is a link at the foot of the sidebar and of the sign-in
  page, and the admin pages wear the same frame.

- **A row that moves shows where it went.** When an item is got, put back, or added again from
  Recent, its name flies from where the row was to where it is now. Adding from Recent no
  longer scrolls the list.

- **The keyboard keeps out of the way.** A tap on an item under Recent adds it without
  bringing the keyboard up over the new row. While the keyboard is up, the add bar of a list
  and of a home shows a keyboard-down button before the mic that puts it away.

- **The Mac app is dropped.** doma is the iPhone app and the web client from here on: on a Mac,
  open your doma's address in a browser and sign in with the code the phone scans, then a
  passkey. The Mac app up to 0.8.0 keeps working against the server but gets no more
  updates, and releases no longer carry a DMG.

- **Tidy items where you see them.** Rename, Merge into and Retire were only in History. A
  swipe on a row under a list's Recent (the row's menu on the Mac) now offers them too, and so
  does a long-press on a suggestion above the add bar: fix a typo, fold a double into the
  right item, or stop an item coming up, without leaving the list.
- **All items.** A row at the foot of History opens every item the family has, the never
  bought ones too, by name with a search field and the same three actions on a swipe.

## 0.8.0 (2026-11-13)

- **Sections for a home's staples.** A home's staples can be split under headers: Fridge,
  Pantry, Cleaning, a person's name. Swipe a staple and choose Move to for a section, None or
  New section; drag a staple past a header to move it there; the + on a header points the add
  bar at it, so what is typed or said next lands in that section. A long-press on a header
  renames it or removes it, which keeps its staples. A section disappears with its last
  staple, and a home without sections looks as before. A tap on a header collapses its
  section to the header and a count, and a second tap opens it; each device remembers which
  are collapsed. Flags, the shopping list and trips
  follow every staple as they did. The web client shows the same headers. The server needs
  this version before the apps' sections reach its web pages and its snapshots.
- **A spot's screen can rename and remove it.** Rename and Remove were only on a long-press of
  the spot's picture on the home screen, where nobody found them. The spot's own screen now has
  them in a More menu beside the camera: Rename opens a field above the picture, Remove asks
  once more and then goes back to the home.

## 0.7.0 (2026-11-08)

- **Cards.** The family's loyalty cards in doma, so the till is two taps from the list: Cards
  is the second tab, and behind the card glyph on every shopping list. A card is a name, a colour, a barcode and, when the server fetched it, the
  shop's logo; the household's by default or one person's, like a list, with Edit, Share with
  the family and Remove behind a swipe. The Card screen draws the barcode large on white at full
  brightness, the phone awake, with the digits under it; the app draws every code itself, Core
  Image for Code 128, QR, Aztec and PDF417 and its own encoders for EAN-13, EAN-8, UPC-A,
  UPC-E, Code 39, Code 93, ITF-14, Codabar and Data Matrix, each proven by reading it back. Add
  a card by camera, by pasting a screenshot of the card in another wallet, or by typing the
  number; the shop's name is suggested from a bundled table of European chains with their
  websites, made from OpenStreetMap's Name Suggestion Index (`scripts/shops/gen.py`, `NOTICE`).
  On the Mac, Cards is a sidebar section.
- **Cards, the logos.** Behind `logos.enabled`, off by default, the server asks logo.dev for a
  shop's logo when a card is added or edited, by the shop's website or, failing that, its name,
  keeps a PNG of at most 256 px beside the household's photos and tells the phones with one
  `card.logo`. A shop logo.dev does not know leaves the card its initials. The phones fetch a
  logo once by its id from `GET /cards/v1/{household}/{card}/logo/{logo}`; another person's
  private card is a 404 there as everywhere. logo.dev is the third and last place the server
  dials, after APNs and the vision model, and the egress gate names it.
- **Cards, the groundwork.** The family's loyalty cards get their table and their events on the
  server and in the apps' store: a card is a name, a colour, a barcode and, later, the shop's
  logo, the household's or one person's. A personal card stays with its person through sync,
  snapshot and export exactly as a personal list does, and the export gains `cards.csv`. No
  screen yet; the Cards screens and the logos follow.
- **Fixed: the phone kept an old staleness.** A device learned the household's time zone and
  "Ask again after" once, when it joined, and never again, so a change made on another device, or
  a value from early testing, stayed on the phone and its flags faded on a different clock than
  everyone else's. The household's time zone and staleness now travel with each membership in
  `GET /api/v1/me`, and the apps take them at every launch and after every join. A doma older
  than this answers without them and the apps keep what they have.
- **Tidy the items from History.** A swipe on an item row in History (the row's menu on the
  Mac) offers Rename and Merge into. Rename changes the name on every list, at every home and in
  every past month. Merge into folds a misspelled or duplicate item into the one to keep, picked
  by typing its name, armed in place; its purchases count under the kept item from then on and the
  old spelling still finds it while typing. Merge was a Mac-only action on a list row until now.
- **Retire an item.** The third action on a History row, armed in place. A retired item leaves
  typing, the usual items, Recent and History; its purchases stay in the export and come back
  with it when someone types its name again in full. A new event, `item.archived`,
  with its fold rule in both folds and the fixture.
- **A blind strike is harder.** A strike and a restore are felt as a firm tap, the row keeps its
  place for two and a half seconds with *Put back* or *Got it* at its edge, and on the phone a tap
  in the first half second after the list or doma comes to the front is ignored. Settings, under
  Lists, turns that off or makes it one or two seconds.

## 0.6.1 (2026-11-07)

- **Fixed: the admin pages behind the proxy on a server that never had a password admin.** With
  `admin.auth = "proxy"` from the first day, the root page sent the admin to Set up doma and the
  Server page failed, both because the password admin's row was missing. The root goes to the
  admin pages, Set up is gone, and the Server page renders without the row.

## 0.6.0 (2026-11-07)

- **From the pictures.** Behind `vision.enabled`, a vision model the server is pointed at looks
  at each new photo of a spot and suggests which staples look low or out. The home screen shows
  the suggestions first, each with Accept and Keep. Off by default; nothing reaches the model
  otherwise. The model is an OpenAI-compatible endpoint, in your own network or not, or Claude
  with `vision.provider = "anthropic"` and an API key.
- **The web client.** The family's lists in a browser at `/app`: the first sign-in by scanning
  the browser's code with the app, or with the camera, whose page hands the code to doma with
  one tap, then a passkey. Lists and a list with add, strike, Not needed
  and Clear; homes with their staples and flags; trips planned, derived and arrived; Family with
  invites, guest links and the person's devices.
- **Tasks lists.** A new list can be for tasks instead of shopping: the same typing, striking
  and clearing, with done instead of got, its own names while typing, and no purchases in
  History or the export. The overview marks it with the checklist symbol.
- **Not needed.** The swipe on a list row, next to Edit, takes an entry off the list without
  counting it as bought, for the mistakes and the changed minds. History, Recent and the usual
  items no longer see them. On the Mac it is in the row's menu.
- **History.** At the foot of the Lists overview, a month at a time: what was bought, how many
  times and how much per unit, for which home, and who shopped. Read from the purchases every
  phone already keeps; nothing new is sent.
## 0.5.0 (2026-11-06)

Phase 2, a second family: a household's devices have a quota, the admin can delete any
household, a backup restores with one script and the drill proves it, the deploy files are
checked against a running stack, and every word a stranger meets before the first list is in
the three languages. On the home, staples are typed, said and dragged as entries are on a list.

- **Pictures pass a proxy sign-in.** The Authelia example's open router gains the photo
  paths, which it and its test had missed: on a host with Authelia in front, pictures could
  neither go up nor come down. A stack built from the example needs the same line.
- **Metrics documented and held to the spec.** `docs/deploy/metrics.md` has the scrape
  config, a dashboard's queries and the alerts; a test keeps every collector's name and
  labels as the spec lists them. The compose file was brought up from the published image
  and walked through setup, a household, an invite, the probes, the metrics and a restart.
- **The permission questions speak Dutch and Slovak.** The camera, microphone and speech
  questions the phone asks on the first scan and the first spoken item follow the app's
  language, as every other word before the first list already did.
- **Restore is drilled.** `scripts/restore.sh` puts a backup zip onto an empty data
  directory, the README says when and how, and `make e2e` backs a live server up, restores
  it and finds every household, device, photo and the admin's second step working.
- **The admin can delete a household with members.** Asked twice on the household's page;
  everything goes, and members left with no household go with their devices. A phone whose
  household is gone keeps its other households syncing, and *Leave this household* removes
  the deleted one from it.
- **A household's devices have a quota.** When the admin has set one, an invite that would
  bring one device too many is refused with a plain message; a rejoin takes no seat and a
  removed device frees one. The e2e smoke now joins a second household with the same key, and
  a UI test joins one from Family and switches.
- **Staples drag into order.** A long press on a staple moves it, as on a list; a new staple
  lands at the end. The home's rows now sit as a list's do.
- **A staple can be said.** The home's add bar has the list's mic: the words land in the
  field, a pause adds them, and one spoken line splits into the staples it names the way a
  list's does. A quantity said or typed with a staple is dropped from its name.
- **A home edits like a list.** No Edit button: a staple is typed into the bar at the bottom,
  with the catalog's matches above it, and a swipe or a long-press on its row offers Rename
  and Remove, armed in place. Renaming a staple renames the item everywhere. The spots' pictures
  moved below the staples, with a `+` at the end of the strip for a new spot and Rename and
  Remove on a long-press.
- **The Nomad job is gone.** The homelab runs compose, by hand or as a Portainer stack; `docs/deploy/`
  keeps the systemd unit, the compose file, the Traefik snippet and the Authelia stack.

## 0.4.1 (2026-11-05)

Planned trips, for the phase-1 gate: a trip is from, to, a date and a list, shared with the
household, and reads only its own list.

- **Trips are planned and shared.** The Trip tab lists the upcoming trips by date and the past
  ones under History; `+` plans one: from, to, a date and the list it shops on, kept in the
  household's log like everything else, so every phone sees the same itinerary. A to-home's
  needs show on the nearest upcoming trip to that home and nowhere else; Add to list goes to
  the trip's list, a long-press offers the others, and only the trip's list says what is on
  it, so the regular groceries on another list stay out of the trip; a trip is cancelled from
  its row, armed in place, and Arrived moves it to History. A trip nobody planned, arrived from
  an older app, keeps the arrival as its date.
- **The apps' store gets every migration.** A migration registered in a `defer` after the
  migrator was already copied out never ran; the entries index it carried arrives now, with the
  trips table's new columns.
- **An item's use count stays right when a name changes hands.** Two items that swapped an
  entry during a rename could leave one of them counted a purchase too many, depending on the
  order the changes arrived in; both are counted again once every row is where it belongs.

## 0.4.0 (2026-11-05)

Phase 1: homes, flags, photos and trips. The gate is one trip between two homes with nothing
bought twice and nothing missing.

- **Homes, flags and trips in the apps.** Two new tabs. Homes shows each home with what it
  misses and its spots' pictures, and makes a home. A home lists its staples with the flag as
  glyph and word, the age once it passes half the staleness, three small buttons on a staple
  nobody has answered for, then the other items flagged there and the trips through it; Edit
  adds staples and spots and removes them; Take photos walks the spots with the camera and the
  pictures go up once their event is accepted. Trip derives Bring, Buy and Check on arrival
  from two homes' flags, adds what to buy to the list, and Arrived moves the packed items'
  flags in one go. The Mac has the same screens in its sidebar, with ⌘2 and ⌘3. Settings'
  staleness is 14 to 365 days. Every new word in Dutch and Slovak.
- **Photos of a spot reach the server.** A picture taken for a spot is kept by the server once
  its photo.added is accepted: decoded and written again as a JPEG with nothing but the pixels,
  at most 1600 px on the long side, with a 320 px thumbnail; a spot keeps the newest five and
  the household's photo quota holds before and after the upload. Members fetch a picture with
  their device's signature or through a link the server signs for an hour; the export carries
  the pictures under photos/ and the admin's pages show what a household's photos take.
- **Settings speaks for the doma in front.** With two domas on one device, Last refreshed and
  any trouble line in Settings are those of the household in front's doma, not the last doma the
  app happened to reach.
- **Lighter on the server.** A device that only pulls no longer waits in the writer's queue,
  and its last-seen is written once a minute instead of on every request; with many devices
  those two were most of the writes the server made and the slow tail of a sync.
## 0.3.0 (2026-11-05)

Two families' domas on one device, and items said with a breath between them.

- **Items said with a breath between them come apart.** The words are timed, so a short
  silence between two of them parts them like a comma; names said in one go stay whole.
- **Two families' domas on one device.** An invite from another doma no longer bounces: the app
  joins it next to the first, with the same device key, and the household switcher groups
  households under each doma's address. A bare invite code goes to the doma of the household in
  front; the name is asked once more for a new doma, filled in with the one used so far. Leaving
  the last household on a doma leaves that doma.
## 0.2.1 (2026-11-04)

The Mac app from Homebrew, and one sign-in behind your proxy.

- **One sign-in behind your proxy.** `admin.auth = "proxy"` hands the admin's sign-in to the
  reverse proxy in front (Authelia): doma takes the name from `Remote-User`, believed only from the
  proxy's addresses with a shared secret, and serves no password form. The default stays doma's
  own password. `docs/deploy/authelia/` is set up that way.
- **doma for Mac from Homebrew.** `brew install --cask w4jnl/tap/doma` installs the Mac app,
  signed with a Developer ID and notarized, on macOS 26 or later; every release updates the cask.

## 0.2.0 (2026-11-04)

Speech, sharing, and a place for the proxy's sign-in.

- **Say an item.** A mic at the end of the add field, on the phone and the Mac: a tap listens,
  what you say lands in the field as the words settle, and a pause adds it as return would. Hold
  it (right-click on the Mac) to choose English, Nederlands or Slovenčina; the choice is kept.
  The words are made on the device and the sound is never kept. One breath can name several
  items: "apples, oranges and bread" is three rows, and names the household already uses are
  told apart from the rest, so "olive oil" stays one.
- **Admin pages behind your proxy's sign-in.** `docs/deploy/authelia/` is a compose stack with
  Traefik and Authelia that puts the setup and admin pages behind Authelia, gated by an LLDAP
  group, and leaves the family's invite and guest links, the apps' paths and the probes open. doma
  keeps its own admin password behind it. A test holds the open paths to the routes.
- **Share a personal list.** Rename's neighbours on a personal list gain *Share with the family*:
  a household list of the same name takes what is still open, and the personal one is archived
  with its history.

## 0.1.0 (2026-11-04)

The first build: phase 0 of the plan, the family's shared lists on doma.

- **Quieter words, your choice of them, and a lock.** A warmer chime. Spoken pushes come at
  most every two minutes per device and then say everything since. Settings gains a switch per
  shared list and one for clears, kept on the server, which composes the words; and a lock
  that covers the app on a return after a chosen time away, from at once to until tomorrow,
  and asks Face ID, Touch ID or the passcode. The flags setting, which belongs to Homes, waits
  for the Homes tab.
- **Each device's own push gateway.** A device says whether its token is a development one when
  it registers it, and the server sends each push to the matching Apple host, so one server
  serves a build from Xcode and the family's TestFlight builds alike. The `push.sandbox` config
  key is gone.
- **The badge while away, and a chime.** A spoken push carries the number of entries others
  added since the phone last spoke to the server, so the icon shows it while the app is away,
  and the app counts for itself after every sync, in the background too. Seen marks move only
  while the app is active and the list on screen, so what came while the phone was locked is
  still new when it is opened. Spoken pushes play the app's own soft two-note chime.
- **Every change pushes.** The guest page's adds, strikes and clears and the server's own events
  (a member removed, a device revoked) now tell the push side the household changed, as the
  apps' sync always did; before, a guest's add reached the phones only on their next poll.
- **Where you left off.** The apps open on the household and the screen last in front: the tab
  on the phone, the list or Family in the Mac's sidebar, the list within a household as before.
  A device that has lost its key says so in Settings and wears the offline badge instead of
  looking fine and never syncing; a device that joins again follows its new key. A Mac debug
  build can sign with a named identity (`DOMA_MAC_IDENTITY` in Local.xcconfig) so the Keychain
  keeps its key across rebuilds.
- **Unseen, not open.** The icon's badge counts what this device has not seen: entries others
  added since each list was last in front, falling as lists are opened. The overview and the
  Mac's sidebar put an accent dot before a list's count while it holds unseen entries, and in
  the list the rows others added since the last visit wear a dot on their symbol for that
  visit. Your own adds never count; the marks live on the device.
- **A word from the family.** A push carries words when someone else added to a list or cleared
  it: "Sam added melk and brood" under the list's name, threaded per list, composed on the
  server from the events since the device was last pushed; your own changes stay silent, and
  checks never speak. The phone asks once after joining; Settings shows whether notifications
  are on and where to change it. Nothing shows while the app is in front, it just syncs.
- **Presence, small.** A struck row names who got it when it was someone else; the offline badge
  says since when after a minute; About carries the lockup. The family's names come with the
  members the Family screen and the foreground refresh already fetch, held in memory only.
- **The Mac's mechanics.** A click selects a row, the symbol strikes it, a double click or
  return edits it, escape leaves a field for the list and typing starts an entry; the add row
  sits under the last open item with its matches beneath; rows are 32pt with hairlines from the
  text, a hovered row on surface, the selected row on accent-soft, the pane left-aligned under
  a title-weight header; mono at the Mac's own sizes. The sidebar shows counts as badges and New
  list as a menu with Just me; every shortcut is in the menu bar; Settings is a window on ⌘,;
  an invite or guest link is a popover; the window opens at 960 by 640. Tooltips throughout.
- **The phone's material.** The add bar is a glass capsule floating over the tab bar, matches
  and chips in the same glass; the tab bar shrinks on scroll. The Lists overview, Family and
  Settings are grouped inset lists with help as footers; the new-list form is two rows with
  Cancel and Create in the toolbar. Invite is the one prominent button; Guest link and Settings
  are plain; Remove and Revoke sit behind a swipe and a long press and arm in the row. Settings,
  an invite and a guest link open one level down instead of as sheets. The divider is a row,
  the first frame is the brand's ground.
- **Rows and motion.** The entry row carries the brand's own open and done symbols, hairlines
  from the name, a quantity column and the note in the system face; the title has a real dot and
  a count that rolls. The list animates: an add scrolls into view with a flash and a soft tap, a
  row from another phone flashes the same way, matches rise from the bar, a put back feels
  lighter than a strike, the sink settles instead of flying, Clear fades the group, armed
  buttons warn and spring, the Recent chevron turns. The offline badge waits for a second
  failure, fades, and says caught up once when the spell ends. Reduce Motion keeps opacity and
  haptics only. Three motion tokens; the dark hairline and surface a step lighter.
- **Open source.** The repository is public under the MIT licence, as vink.
- **The apps, phase 0, step 1.** The iPhone and Mac projects under `app/` from XcodeGen, with
  GRDB pinned, the design tokens in Swift with a test against `tokens.json`, the brand's custom
  symbols exported from the pictograms, and the `mac-*` and `ios-*` make targets.
- **The apps, phase 0, step 2.** DomaKit under `app/shared`: the local store with the household
  tables, the log, the outbox and the cursor; the Swift fold, the same rules as the server's and
  tested against the same fixture in every order, with a base for devices that join through a
  snapshot; the device key in the Keychain and the signed client; invite acceptance; the syncer
  with its triggers, background refresh and silent push on the phone.
- **The apps, phase 0, step 3.** The screens: Scan with the camera and Paste a link; Lists;
  the List with the add field and its matches, strike and restore, Clear and shake to clear,
  Recent, shop mode, reorder, and the long-press menu (For a home, Bought, Rename, Merge with);
  Family with members, invites as a QR with Share, guest links, Remove and Leave armed in
  place; Settings; the Mac in a split view with its keyboard. English, Dutch and Slovak.
- **The apps, phase 0, step 4.** The UI tests against a throwaway doma (`make ui-test`): join
  from a QR picture, add, strike and clear, add while offline and then sync, the invite's QR;
  the snapshots of every screen in light and dark at two Dynamic Type sizes on both platforms
  (`make snapshots` records, the test suites compare).
- **The apps, phase 0, step 5.** The TestFlight path: the push entitlement for device builds,
  `make ios-testflight` with the App Store Connect export, and the apps' READMEs.
- **The server, phase 0.** `doma serve` with `doma.toml` and `DOMA_*` overrides; the setup page
  that shows once; households with their default list and first home; the owner invite as a QR;
  invites and roles; device keys with a signature on every app request; `POST /sync/v1` with
  cursors, paging and snapshots; the fold that gives the same tables in any order of events, with
  the fixture the apps share; nightly snapshots and retention; the export zip; silent push behind
  `push.enabled` with the APNs key encrypted at rest; the admin pages (households, devices,
  quotas, export, backup, log level, a second step on sign-in); guest links and the guest view.
  The apps are next.
- **Reinstall keeps the seat.** A phone whose key already belongs to the household, after the
  app was reinstalled, gets its membership back from any valid invite instead of "you are
  already in this household"; the invite stays unused.
- **Lists you can read and manage.** The Lists screen says how many items are still to get,
  under the household name and per list; the new-list form says what it makes and who will see
  it; a long-press or swipe on a list offers Rename and Archive, armed in place. Invite and
  Guest link are words in the Family toolbar; the flags setting waits for the first home. A
  strike and a clear answer with a haptic, struck rows sink, and an empty list shows the mark
  and one line of help.
- **Lists have a colour.** Six list colours in the design system, chosen as a row of dots
  when a list is made; the dot sits before the list's name on the phone and in the Mac sidebar.
  The default list wears the accent.
- **A tap lands in the same frame.** The local store is a WAL pool: screens read on their own
  connections and refresh after a commit instead of inside it, the syncer never holds a frame,
  a clear replays only the keys it can close, the catalog answers 80 ms after the last
  keystroke off the main thread, and a screen makes its observations before its first frame.
- **The list, redesigned.** One layout at home and in the shop, no shop mode: rows at 52pt, the
  add bar pinned at the bottom with the catalog's matches above it and the usual items as chips,
  the screen awake while a list is in front. A tap strikes the row where it is, with a pop and a
  haptic, and it keeps its place for a breath so a second tap takes it back; then it sinks under
  a divider that counts the got and holds Clear. Swipe left to edit the line; long-press drags.
  Shake-to-clear and the long-press menu are gone from the phone.
- **A second device.** Settings has *Add a device*: a QR valid for a day that a Mac or a new
  phone scans to join as the same person, with its own key and every household the person is in,
  instead of becoming a second member. The invites table gains `for_person_id`; the accept answer
  carries the person's name.
- **The Mac, usable.** New list sits at the foot of the sidebar and opens a small form there,
  so it no longer hides in the toolbar's overflow; a right-click on a list offers Rename, Colour
  and Archive; the sidebar selects in the accent; the list pane carries its own title, rows no
  wider than a readable column, the field live from the start, Got it and Put back in the
  row's menu, and the delete key strikes the selected row.
- **Open into the list.** The Lists tab opens the last-used list; a Lists button at the top left
  and a second tap on the tab open the overview. Sections read Household and Just me, a new list
  takes the next free colour, Family has its own title with the household under it, Settings is
  plain rows like every other screen, and Remove, Revoke and Leave stay quiet until armed.
