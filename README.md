# Předávka

Klidná koordinace kuchyně a placu bez koukání do obrazovek. Kuchaři **slyší** nové objednávky z reproduktoru
na předávce, berou si je z fronty jedním stiskem, obsluha vidí na jednom displeji **za kolik minut co dorazí a na
jaký stůl**, a jídlo, které leží na předávce, si po pár minutách samo řekne o vyzvednutí.

Vše běží lokálně na LAN (jeden mini PC), bez cloudu, česky. Plán: [`docs/PLAN.md`](docs/PLAN.md).

## Stav (2026-12-18)

| Krok plánu (§8) | Stav |
|---|---|
| Repo, struktura, docs | ✓ |
| Spike 1: Piper cs → Snapcast, latence < 1 s | ✓ 136–196 ms do Snapcast FIFO (`piperd`); reálný snapserver + 2 klienti zatím neověřeno → [zpráva](docs/spikes/01-tts-snapcast.md) |
| Spike 2: ESC/POS proxy | ✓ parser + proxy + testy → [zpráva](docs/spikes/02-escpos.md) |
| Spike 3: displeje `kitchen` / `floor` | ✓ web (vestavěný) + Flutter → [zpráva](docs/spikes/03-display.md) |
| Fáze 1 jádro: event store, fronta, claim, ETA, učení prep-time, eskalace, fire chodů, WS hub, admin, simulátor | ✓ (bez pilotu) |
| Příprava pilotu: rastrový bon, vzorek bonu z pokladny, sloučené hlášky, kompaktní plac, měření, kontrola konfigurace, postup a návody | ✓ → [`docs/pilot-runbook.md`](docs/pilot-runbook.md) |
| Instalace na Linux jedním příkazem | ✓ testy na falešném stroji; **na čistém stroji neověřeno** → [postup](docs/install-linux.md) |
| Instalace na Windows 11 jedním příkazem (služba, nativní zvuk) | ✓ první instalace na skutečném Windows 11 Pro prošla 1. 1. 2027 (11 kroků, služba běží); hlasu nebylo rozumět, oprava kódování je ve vydání `windows-test-2` a **na Windows ještě není ověřená**; neověřeno: druhé spuštění, aktualizace, zvuk ze služby, restart → [postup](docs/install-windows.md), [zkouška](docs/windows-test.md) |
| Zkouška na cílovém stroji: hlas v klidu (latence pod 1 s) | neověřeno, čeká na cílový stroj → [postup](docs/target-machine-test.md) |
| Zkouška na cílovém stroji: simulovaná špička (chyby, rychlost syntézy, zátěž) | neověřeno, čeká na cílový stroj |
| Zkouška na cílovém stroji: Snapcast, dva klienti bez ozvěny | neověřeno, čeká na cílový stroj |
| Zkouška na cílovém stroji: návrat po výpadku proudu | neověřeno, čeká na cílový stroj |
| Fáze 0 (pilotní restaurace), fáze 2–5 | – |

## Rychlý start (macOS, vývoj)

```bash
make run          # server na :8088, hlas přes `say` (Zuzana), ESC/POS proxy na :9100 bez tiskárny
make bon          # pošle zkušební bon (stůl 7) do proxy
make sim          # simulovaný provoz: objednávky + kuchaři + expo
```

Otevři http://localhost:8088 → plac, předávka, tablet, nastavení a jednotlivé stanice kuchyně.

## Dětská restaurace (hra doma)

`config.kids.yaml`: jedna stanice „Kuchyň“, dětské menu s obrázky (`art/kids/`, jinak emoji), vaření 1–2 min,
rychlé urgence, vlastní `kids.db`. Mac je server i reproduktor, ostatní zařízení jen otevřou prohlížeč na stejné Wi-Fi.

```bash
make run CONFIG=config.kids.yaml      # macOS povolí příchozí spojení; IP Macu: ipconfig getifaddr en0
```

| Role | Zařízení | Adresa |
|---|---|---|
| číšník | telefon | `http://<IP>:8088/tablet.html` |
| kuchař | tablet | `http://<IP>:8088/kitchen.html?station=kuchyn` |
| expedient (rodič) | Mac | `http://<IP>:8088/pass.html` |
| plac | druhý telefon | `http://<IP>:8088/floor.html` |

Novou hru začneš smazáním `kids.db`.

## Pražské restaurace (reálná menu)

Společný katalog jídel `menus/praha/dishes.yaml` (646 jídel z lístků pražských restaurací podle
[žebříčku Praguest](https://www.praguest.com/cz/nejlepsi-restaurace-v-praze)) a každá restaurace má vlastní menu
`menus/praha/<restaurace>.yaml`, které z katalogu bere jídla jen podle `sku` (stanici, čas apod. si může přepsat).
`name` je krátký název na displeje, `aliases` drží celé názvy z lístků, takže bon z pokladny trefí správné jídlo.
Fotky `art/praha/<sku>.jpg` jsou společné (FLUX.1-schnell, prompty v [`art/praha/README.md`](art/praha/README.md)).

| Restaurace | Config | Jídel |
|---|---|---|
| U Matěje | `menus/praha/umateje.yaml` | 20 |
| Steiner's (Grand Hotel Bohemia) | `menus/praha/steiners.yaml` | 17 |
| Folklore Garden | `menus/praha/folklore-garden.yaml` | 11 |
| Ribs of Prague | `menus/praha/ribs-of-prague.yaml` | 26 |
| Masaryčka | `menus/praha/masarycka.yaml` | 32 |
| Pivovar U Supa | `menus/praha/u-supa.yaml` | 27 |
| Restaurace Obecní dům | `menus/praha/obecni-dum.yaml` | 27 |
| The Artisan (Marriott) | `menus/praha/the-artisan.yaml` | 42 |
| ZEM (Andaz Prague) | `menus/praha/zem.yaml` | 34 |
| ZINC (Hilton Old Town) | `menus/praha/zinc.yaml` | 22 |
| Isaac's BBQ | `menus/praha/isaacs-bbq.yaml` | 28 |
| Hard Rock Cafe Prague | `menus/praha/hard-rock.yaml` | 33 |
| Les Moules | `menus/praha/les-moules.yaml` | 45 |
| The Dutch Pub | `menus/praha/dutch-pub.yaml` | 42 |
| La Gare | `menus/praha/la-gare.yaml` | 37 |
| Marina Ristorante | `menus/praha/marina.yaml` | 61 |
| Indian Jewel | `menus/praha/indian-jewel.yaml` | 76 |
| Buddha-Bar Prague | `menus/praha/buddha-bar.yaml` | 64 |
| Asian Temple | `menus/praha/asian-temple.yaml` | 97 |
| Sansho (oběd a bar) | `menus/praha/sansho.yaml` | 12 |
| Gran Fierro | `menus/praha/gran-fierro.yaml` | 27 |
| Lola Vermut y Tapas | `menus/praha/lola.yaml` | 25 |
| La Bodeguita del Medio | `menus/praha/bodeguita.yaml` | 46 |
| Pytloun Sky Bar | `menus/praha/pytloun-sky-bar.yaml` | 14 |
| Deer Restaurant | `menus/praha/deer.yaml` | 45 |
| Fly Vista Rooftop | `menus/praha/fly-vista.yaml` | 48 |
| BRICK'S | `menus/praha/bricks.yaml` | 39 |
| všechno z katalogu | `menus/praha/vse.yaml` | 646 |

Bez jídelního lístku na webu (přeskočeno): Talíř, Zlatá Praha (jen degustační menu), 1890 (NH Carlo IV), Augustine (web nejde otevřít), Old Armoury (jen nápoje), Puro Gelato, Steiner & Kovarik (čokoláda), Muna (jen Instagram).

```bash
make run CONFIG=menus/praha/u-supa.yaml
```

Celou restauraci přidá `python3 tools/menubatch.py <data.py>` (formát dat popsaný v nástroji). Nové jídlo ručně: řádek do `dishes.yaml` (+ řádek `sku | subj` do `art/praha/README.md` na fotku), pak `- {sku: …}` do menu restaurace.

## Komponenty

```
cmd/server            predavka-server (jedna binárka, SQLite, vestavěné web displeje)
cmd/install           predavka-install: instalace na Ubuntu/Debian jedním opakovatelným příkazem
cmd/relay             predavka-relay: tisk bonů nezávislý na serveru, fronta úloh na disku (docs/relay.md)
internal/queue        stav objednávek z event logu, přechody, snapshoty, časovače a eskalace, fire chodů
internal/eta          prep-time (statický → naučený p50/p90 z posledních 50 vaření), ETA položek a stolů
internal/tts          hlášky v češtině (číslovky, skloňování), fronta hlášek s prioritou, Piper/say → přehrávač/Snapcast
internal/ingest/escpos  proxy mezi pokladnou a bonovací tiskárnou + parser bonů (CP852/CP1250)
internal/hub          WebSocket snapshoty pro displeje
internal/api          HTTP API (docs/protocol.md)
internal/store        SQLite: append-only události, vzorky doby přípravy, nastavení
web/                  displeje v prohlížeči: kitchen, pass, floor, tablet, admin
apps/display          Flutter aplikace (Android TV / tablet / web)
tools/sim             simulátor provozu
tools/escpos-send     zkušební bon do proxy/tiskárny
tools/escpos-capture  záznam surových dat, která pokladna posílá na tiskárnu (volitelně s přeposláním)
tools/escpos-parse    co parser z uloženého bonu přečte; `-add` z něj udělá testovací vzorek
tools/report          měření pilotu z event logu: doba na předávce (medián, p90), eskalace, objednávky za hodinu, CSV za den
deploy/               systemd, Snapcast, piperd.py
docs/                 plán, protokol, hlášky, postup pilotu a návody pro personál, instalace, zprávy ze spiků, config.example.yaml
```

## Jak to funguje

- **Stav položky:** `NEW → CLAIMED → COOKING → READY → PICKED → SERVED` (+ `HOLD` pro další chod, `VOID`).
  Každá změna je událost v SQLite; po restartu se stav přehraje z logu.
- **Chody:** položky vyššího chodu čekají v `HOLD`. Auto fire je uvolní, když je předchozí chod venku a uplynula
  `course_gap` mínus doba přípravy nejdelší položky — hlavní tak dorazí zhruba po mezeře. Expo může fire dát ručně.
- **ETA:** `fronta před položkou / paralelismus stanice + p50`; po claimu `claimed_at + p50 − teď`.
  ETA stolu = max položek aktuálního chodu; na placu se mění nejvýš 1× za 30 s.
- **Učení:** každé claim → ready je vzorek; od 5 vzorků se místo odhadu šéfkuchaře použije naměřené p50/p90.
- **Eskalace:** viz tabulka v [`docs/voice-lines.md`](docs/voice-lines.md). Přetažené vaření jen displej, bez hlasu.
- **Měření:** každá eskalace je také událost v logu (`escalation`), takže po restartu nezazní znovu a
  `go run ./tools/report -db predavka.db -csv run/reports` z logu spočítá medián a p90 doby READY → PICKED, počty
  eskalací a objednávky za hodinu; do CSV zapíše jeden soubor za provozní den (den začíná ve 4:00).
- **Tichý režim:** bez hlasu, displeje + push (webhook, např. ntfy → hodinky) běží dál.
- **Plac:** do šesti stolů jeden velký řádek na stůl. Když je jich víc a obrazovka je aspoň 900 bodů široká, přepne se
  na kompaktní mřížku (web i aplikace): všechny stoly jsou vidět najednou bez posouvání, buňka ukazuje číslo stolu,
  čas a stav. Zkouška s 15 stoly: `go run ./tools/scenarios -serve :8091 -scenario full` a `http://localhost:8091/floor.html`.

## Produkce (N100, Linux)

```bash
make linux                                  # bin/predavka-{server,install,report}-linux-amd64 (bez CGO)
scp bin/predavka-*-linux-amd64 <uživatel>@<adresa-boxu>:
sudo ./predavka-install-linux-amd64         # na boxu; jde opakovat, existující config.yaml nepřepíše
```

Celý postup od Ubuntu Serveru po kontrolní seznam: [`docs/install-linux.md`](docs/install-linux.md). Instalátor nastaví
jméno `predavka.local`, účet a službu systemd, hlas Piper, zákaz uspávání a firewall. Na skutečném stroji zatím
neověřeno.

Windows 11 (Home i Pro, jeden reproduktor u počítače): `make windows`, potom na počítači v PowerShellu jako správce
`.\predavka-install-windows-amd64.exe`. Založí službu Windows, hlas, firewall, zákaz uspávání a aktivní hodiny
aktualizací; jméno počítače nemění. Postup je v [`docs/install-windows.md`](docs/install-windows.md), zkouška s dvěma
telefony v [`docs/windows-test.md`](docs/windows-test.md); hotový balík je u vydání `windows-test-…` na GitHubu
(`make windows-zip`). První instalace na skutečném Windows 11 Pro prošla 1. 1. 2027, hlasu ale nebylo rozumět; oprava
na Windows ještě ověřená není. Synchronní zvuk na víc reproduktorů (Snapcast) je jen na Linuxu.

Tisk nezávislý na serveru: s [`predavka-relay`](docs/relay.md) se bony tisknou, i když server neběží, a po jeho startu
se doplní na displeje, každý jednou. Zapíná se ručně (`escpos.relay: true` a vlastní jednotka systemd); bez něj tiskne
vestavěná proxy jako dosud.

Před prvním spuštěním a po každé úpravě konfigurace: `predavka-server -config config.yaml -check`. Zkontroluje menu
a stanice (i názvy z bonu, které by vedly na dvě jídla), regexy bonu, dosažitelnost tiskárny a zvukový výstup; s `-speak`
navíc přehraje zkušební hlášku. Vypíše řádek za každou oblast (`OK` / `POZOR` / `CHYBA`) a při chybě skončí kódem 1.

Snapcast a reproduktory: [`deploy/snapcast.md`](deploy/snapcast.md). Beta test na iPadu a iPhonu: [`docs/beta-ios.md`](docs/beta-ios.md). Displeje: Android TV/tablet s Flutter
aplikací, nebo prohlížeč na `http://predavka.local:8080/floor.html`.

## Pilot v podniku

[`docs/pilot-runbook.md`](docs/pilot-runbook.md) vede od pozorování přes instalaci a první špičku po vyhodnocení po čtyřech
týdnech; na konci má zkoušku celého postupu na simulaci. K vytištění:

| Dokument | Pro koho |
|---|---|
| [`docs/pilot-observation.md`](docs/pilot-observation.md) | šablona pro pozorování provozu před pilotem |
| [`docs/pilot-guide-kitchen.md`](docs/pilot-guide-kitchen.md) | kuchyň, jedna stránka |
| [`docs/pilot-guide-floor.md`](docs/pilot-guide-floor.md) | obsluha, jedna stránka |
| [`docs/pilot-fallback.md`](docs/pilot-fallback.md) | karta k pokladně: návrat k přímému tisku do jedné minuty |

## Jazyky displejů

Displeje (Flutter aplikace i webové stránky) mají rozhraní ve 45 jazycích (cs, en, ar, bn, ca, da, de, el, es, fi,
fr, gu, he, hi, hr, hu, id, it, ja, kn, ko, ml, mr, ms, nb, nl, or, pa, pl, pt-BR, pt-PT, ro, ru, sk, sl, sv, ta,
te, th, tr, uk, ur, vi, zh-Hans, zh-Hant; RTL: ar, he, ur). Jazyk se řídí zařízením nebo prohlížečem; na webu ho jde
přepnout na rozcestníku (`/`) nebo přes `?lang=de`.

- Flutter: `apps/display/lib/l10n/app_*.arb` (zdroj `app_cs.arb`), `flutter gen-l10n` běží s `flutter pub get`.
- Web: `web/i18n/<jazyk>.json` (zdroj `cs.json`), načítá `web/i18n.js`; test `web/i18n_test.go` hlídá shodu klíčů.
- Strojové překlady, k revizi rodilými mluvčími.
- **Zůstává česky:** hlasové hlášky a titulek hlášek (`internal/tts`, český hlas Piper), chybové zprávy serveru a
  názvy položek menu/stanic z konfigurace. Značka „Předávka“ se nepřekládá.
- Webové displeje spoléhají na systémové fonty; Flutter web build bez internetu nemá fonty pro některá písma (indická,
  thajština, arabština, CJK), nativní aplikace (Android, macOS) používají systémové fonty.

## Testy

```bash
make test         # go vet + go test + flutter analyze + flutter test
```
