# Pilot — postup od pozorování po vyhodnocení

Pro toho, kdo pilot vede. Šest fází za sebou; každá má, co je potřeba, co se dělá a podle čeho poznáš, že je hotová.
Dokud není fáze hotová, další nezačínej.

| Fáze | Kde | Jak dlouho | Výstup |
|---|---|---|---|
| 1. Pozorování | v podniku, za provozu | jedna směna se špičkou | vyplněná šablona, vzorek bonu, výchozí čísla |
| 2. Příprava | doma | 1–2 dny | konfigurace podniku, která projde kontrolou; připravený box |
| 3. Instalace | v podniku, **mimo provoz** | asi 2 hodiny | bon z pokladny se vytiskne, zazní a je na displeji; nacvičený návrat |
| 4. První špička | v podniku, za provozu | jedna směna | zápis ze směny, první čísla |
| 5. Čtyři týdny | podnik sám, kontrola jednou týdně | 4 týdny | týdenní čísla a záloha |
| 6. Vyhodnocení | s provozním | jedna schůzka | rozhodnutí: pokračovat, upravit, nebo ukončit |

**Dvě pravidla pro celý pilot**

1. **Papírový bon platí vždy.** Pokladna tiskne dál jako dřív, Předávka bony jen čte po cestě. Kuchyň může kdykoli
   vařit jen z papíru.
2. **Tisk má přednost před Předávkou.** Když se bony netisknou nebo se zpožďují, nic se neopravuje za provozu:
   provozní vrátí tisk přímo na tiskárnu podle [`pilot-fallback.md`](pilot-fallback.md) (do jedné minuty) a příčina
   se hledá po směně.

Co vytisknout a vzít s sebou: [`pilot-observation.md`](pilot-observation.md) (fáze 1),
[`pilot-guide-kitchen.md`](pilot-guide-kitchen.md), [`pilot-guide-floor.md`](pilot-guide-floor.md) a
[`pilot-fallback.md`](pilot-fallback.md) (fáze 3).

---

## Fáze 1 — Pozorování

**Potřebuješ:** vytištěnou šablonu, stopky v telefonu, notebook s tímto repem ve stejné síti jako pokladna.
Žádná technika se zatím neinstaluje.

1. Projdi šablonu [`pilot-observation.md`](pilot-observation.md) od shora dolů. Části „Provoz“ a „Menu a doby přípravy“
   vyplň se šéfkuchařem před špičkou, „Průtok“ a „Předávka“ čárkuj během ní.
2. **Výchozí čísla** jsou to, s čím se pilot na konci porovná. Bez nich nejde nic vyhodnotit:
   - jak dlouho leží hotové jídlo na předávce (stopky na 10 talířů, zapiš všech 10 časů, ne jen průměr);
   - kolikrát za hodinu se obsluha přišla ptát do kuchyně a kolikrát se křičelo přes pult;
   - kolik objednávek za hodinu je ve špičce.
3. **Vzorek bonu** podle části „Vzorek bonu“ v šabloně: `escpos-capture` zachytí zkušební objednávku,
   `escpos-parse` ukáže, co z ní Předávka přečte.
4. Zapiš si, kde se v pokladně mění adresa kuchyňské tiskárny a jestli pokladna umí mít dvě tiskárny najednou.
   Od toho se odvíjí návrat k přímému tisku.
5. Vyplň „Rozhodnutí“ na konci šablony.

**Hotovo, když:** šablona je vyplněná, máš aspoň jeden vzorek bonu v `run/captures/` a `escpos-parse` z něj přečte stůl
a položky.

**Pilot nezačínej, když:**

| Zjištění | Co s tím |
|---|---|
| Bon je obrázek (`escpos-parse` hlásí rastrový bon) | V pokladně přepnout tisk bonů na text. Když to nejde, bony Předávka nepřečte; zbývá zadávání na tabletu a to je jiný pilot. |
| Tiskárna je připojená přes USB nebo Bluetooth | Proxy umí jen síťovou tiskárnu na portu 9100. |
| Pokladna tiskne přes cloud výrobce, ne přímo na adresu tiskárny | Stejné jako výše, proxy se nemá kam postavit. |
| Na předávce nikdo nestojí a obsluha chodí po 10 minutách | Hlášky nemá kdo slyšet; domluvit s provozním, kdo bude odklikávat vyzvednutí. |

---

## Fáze 2 — Příprava

**Potřebuješ:** vyplněnou šablonu, vzorky bonů, box (viz [`install-linux.md`](install-linux.md)).

1. **Konfigurace podniku.** Zkopíruj `docs/config.example.yaml` do `config.yaml` a přepiš:
   - `stations`: stanice podle šablony; `parallelism` = kolik položek stanice dělá naráz;
   - `menu`: každá položka z bonu. `name` krátce (jde na displej), přesný název z bonu do `aliases`,
     `prep` = „typicky“, `prep_p90` = „ve špičce“, `say` = tvary pro hlas (viz [`voice-lines.md`](voice-lines.md));
   - `escpos.forward`: adresa tiskárny; `escpos.charset` podle vzorku.
2. **Vzorek proti konfiguraci:** `go run ./tools/escpos-parse -config config.yaml run/captures/*.bin`.
   Nesmí zůstat žádný název „není v menu“. Položka mimo menu spadne na první stanici a hlas ji přečte tak, jak je na bonu.
3. **Kontrola:** `go run ./cmd/server -config config.yaml -check`. Musí skončit bez `CHYBA`.
   (Tiskárna doma dosažitelná není, tenhle jeden řádek je doma v pořádku.)
4. **Poslech.** Pusť server se svou konfigurací a simulovanou špičku a poslouchej deset minut:
   `make run CONFIG=config.yaml` a vedle `make sim`. Oprav tvary v `say`, které znějí špatně.
5. **Box.** Nainstaluj podle [`install-linux.md`](install-linux.md), nahraj `config.yaml` do `/opt/predavka/` a projdi
   doma [zkoušku na cílovém stroji](target-machine-test.md). Po ní smaž zkušební data.
6. **Vytiskni** oba návody a kartu návratu k přímému tisku. Do karty doplň kroky pro konkrétní pokladnu (z fáze 1).

**Hotovo, když:** kontrola projde, vzorek bonu se přečte celý, box po vytažení ze zásuvky sám naběhne a mluví.

---

## Fáze 3 — Instalace v podniku

**Kdy:** mimo provoz, s provozním a aspoň jedním kuchařem. Počítej dvě hodiny.

1. **Box** na místo podle rozhodnutí z fáze 1: síťový kabel, napájení, reproduktor mimo páru. V routeru mu rezervuj
   adresu.
2. **Kontrola na místě:** `cd /opt/predavka && sudo -u predavka ./predavka-server -check -config config.yaml -speak`.
   Teď už musí projít i tiskárna a z reproduktoru zazní zkušební věta.
3. **Pokladna.** Kuchyňské bony přesměruj na adresu boxu, port 9100. Původní tiskárnu v pokladně **nemaž**:
   když pokladna umí dvě tiskárny, nech tam obě a jen přepni, na kterou jdou kuchyňské bony.
4. **Zkušební objednávka z pokladny** (dvě položky, jedna s poznámkou). Musí platit všechno najednou:
   bon se vytiskl jako vždy, objednávka je na displeji stanice, zazněla hláška.
5. **Displeje:** plac `http://predavka.local:8080/floor.html`, stanice `…/kitchen.html?station=<id>`, předávka
   `…/pass.html`. Na televizi a tabletech vypni uspávání obrazovky.
6. **Hlasitost** se zapnutou digestoří a myčkou. Hláška musí být rozumět u nejvzdálenější stanice.
7. **Nácvik návratu k přímému tisku** podle [`pilot-fallback.md`](pilot-fallback.md). Dělá ho provozní, ne ty,
   a stopuješ: od „bony se netisknou“ po vytištěný zkušební bon nejvýš **jedna minuta**. Potom vrať tisk zpátky
   přes box. Čas zapiš na kartu.
8. **Zaškolení, deset minut.** Kuchyň podle [`pilot-guide-kitchen.md`](pilot-guide-kitchen.md), obsluha podle
   [`pilot-guide-floor.md`](pilot-guide-floor.md). Každý si jednou ťukne: kuchař „beru“ a „hotovo“, obsluha
   „Vyzvednuto“. Návody pověs u stanice a u předávky, kartu návratu u pokladny.
9. Zkušební objednávky doklikej až do „Vyzvednuto“, ať ráno nezačíná displej se starými stoly.

**Hotovo, když:** bod 4 platí, návrat se vešel do minuty a každý ze směny si displej jednou osahal.

**Když se návrat do minuty nevejde,** pilot nespouštěj. Nejdřív zjednoduš kroky v pokladně (druhá tiskárna místo
přepisování adresy) a nácvik zopakuj.

---

## Fáze 4 — První špička

Buď na místě celou směnu. Do provozu nezasahuj, dívej se a piš.

**Před otevřením (5 minut):** `systemctl status predavka` běží, displeje jsou připojené (stránka Nastavení ukazuje
jejich počet), zkušební bon projde.

**Co sledovat**

| Co | Kde | V pořádku |
|---|---|---|
| Bony se tisknou stejně rychle jako dřív | u tiskárny | žádné zpoždění proti minulému týdnu |
| Hláška přijde hned po bonu | sluchem; přesně stránka Nastavení (latence hlasu) | do jedné vteřiny |
| Kuchaři si objednávky berou | displej stanice | oranžových lístků ubývá |
| Obsluha odklikává vyzvednutí | displej předávky | stoly „hotovo“ nezůstávají viset |
| Varování o rastrových bonech | stránka Nastavení, žlutý pruh | žádné |
| Chyby | `journalctl -u predavka -f` | žádný řádek `ERROR` |

**Co dělat, když**

| Stane se | Udělej |
|---|---|
| Bony se netisknou nebo se zpožďují | Návrat k přímému tisku. Hned, bez zkoumání. |
| Hlášek je moc, kuchyň je přestává vnímat | Tlačítko **Tichý režim** na displeji předávky. Displeje běží dál. Po směně uprav prahy. |
| Displej ukazuje „Spojení se serverem ztraceno…“ | Obnov stránku. Když nepomůže a bony se tisknou, nech to na po směně. |
| Nikdo neodklikává „Vyzvednuto“ | Nepřipomínej za provozu víc než jednou. Zapiš si to; je to hlavní téma po směně. |
| Položka na displeji je na špatné stanici | Zapiš název z bonu; po směně doplň `aliases` v menu. |

**Po směně (30 minut s provozním)**

1. Čísla za den: `cd /opt/predavka && sudo -u predavka ./predavka-report -db predavka.db`. Nástroj nainstaluje
   instalátor, když vedle něj leží `predavka-report-linux-amd64` (staví ho `make linux`). Jde pustit za běhu serveru.
2. Zeptej se kuchyně a obsluhy: co rušilo, co chybělo, co bylo dobře. Zapiš doslova.
3. Uprav nejvýš dvě věci (typicky prahy ve stránce Nastavení a chybějící `aliases`). Po úpravě konfigurace
   `-check` a restart služby.
4. Rozhodni s provozním: pokračovat zítra, nebo se vrátit k přímému tisku a opravit doma.

**Hotovo, když:** směna proběhla bez návratu k přímému tisku, nebo je jasná příčina a oprava.

---

## Fáze 5 — Čtyři týdny

První týden se stav každý den po směně (stačí telefonem s provozním). Potom jednou týdně na místě, mimo provoz:

1. **Čísla:** `cd /opt/predavka && sudo -u predavka ./predavka-report -db predavka.db -from <pondělí> -to <neděle> -csv reports`.
   Data se zadávají jako `2027-01-11`. CSV za každý den si odnes.
2. **Záloha:** `sudo systemctl stop predavka`, zkopíruj `/opt/predavka/predavka.db` a `config.yaml` na flash disk,
   `sudo systemctl start predavka`.
3. **Varování:** stránka Nastavení (rastrové bony) a `journalctl -u predavka --since "7 days ago" -p warning`.
4. **Úpravy:** nejvýš jedna změna prahů za týden, jinak nepoznáš, co zabralo. Každou změnu zapiš s datem.
5. **Aktualizace** serveru jen mimo provoz a jen když opravuje něco, co v podniku vadí
   ([`install-linux.md`](install-linux.md), část 6). Po aktualizaci zkušební bon.

**Deník pilotu** (stačí sdílená poznámka): každý návrat k přímému tisku (kdy, proč, jak dlouho), každá změna nastavení,
každá připomínka personálu.

Box je jen v místní síti, vzdálený přístup nemá. Když je potřeba zásah mezi návštěvami, provozní vrátí tisk přímo
na tiskárnu a počká se na další návštěvu.

**Ukonči pilot dřív, když:** tisk přes box selhal dvakrát za týden; personál nechává Tichý režim zapnutý celé směny;
nikdo neodklikává „Vyzvednuto“ ani po druhém týdnu (čísla pak nic neříkají).

---

## Fáze 6 — Vyhodnocení

**Potřebuješ:** výchozí čísla z fáze 1, CSV ze čtyř týdnů, deník pilotu.

| Otázka | Odkud | Výchozí stav (fáze 1) | Pilot (4. týden) |
|---|---|---|---|
| Jak dlouho leží hotové jídlo na předávce? | `report`: medián a p90 READY → PICKED | stopky na 10 talířů | |
| Kolikrát za směnu jídlo na předávce zestárlo? | `report`: eskalace „stárne na předávce“ | – | |
| Kolikrát objednávka čekala na kuchaře? | `report`: eskalace „čeká na kuchaře“ | – | |
| Kolik objednávek za hodinu ve špičce? | `report`: špička | čárky po 15 minutách | |
| Kolikrát se obsluha přišla ptát do kuchyně? | pozorování jedné směny ve 4. týdnu | čárky ze šablony | |
| Kolikrát se vracelo k přímému tisku? | deník | – | |

Porovnávej týden 4 s týdnem 1 a s výchozím stavem. Týden 1 je zaučování a sám o sobě nic neříká.

**Otázky pro personál** (každému zvlášť, doslova zapsat): Co bys nechal? Co bys vypnul? Chyběla by ti Předávka,
kdyby zítra zmizela? Co ti na ní vadilo ve špičce?

**Rozhodnutí** s provozním: pokračovat, upravit a zkusit další měsíc, nebo ukončit. Při ukončení: návrat k přímému
tisku (tentokrát natrvalo), box odvézt, vytištěné návody sundat. Databáze obsahuje čísla stolů, názvy jídel a časy,
žádná jména ani platby.

---

## Zkouška postupu na simulaci

Celý postup jde projít na jednom počítači bez pokladny a tiskárny, trvá asi čtvrt hodiny. Tiskárnu hraje
`escpos-capture` (co „vytiskne“, uloží do souboru), pokladnu `escpos-send`, provoz `sim`. Porty jsou zvolené tak, aby
nevadily běžícímu vývojovému serveru. Zvuk je vypnutý, hlášky jsou jen v logu.

```bash
make build
mkdir -p run/walk && cd run/walk
sed -e 's|^listen: .*|listen: "127.0.0.1:18110"|' -e 's|^data_file: .*|data_file: "walk.db"|' \
    -e 's|^tts: .*|tts: {engine: none}|' \
    -e 's|^escpos: .*|escpos: {enabled: true, listen: "127.0.0.1:19110", forward: "127.0.0.1:19111", charset: cp852}|' \
    ../../config.dev.yaml > walk.yaml
echo 'settings: {course_gap: 1m}' >> walk.yaml      # kratší mezera mezi chody, ať zkouška netrvá hodinu
```

| Krok postupu | Příkaz | Co má vyjít |
|---|---|---|
| F1: vzorek bonu | `../../bin/escpos-capture -listen 127.0.0.1:19111 -out captures &`<br>`../../bin/escpos-send -addr 127.0.0.1:19111 -table 7` | v `captures/` je jeden soubor `.bin` |
| F2: vzorek proti konfiguraci | `../../bin/escpos-parse -config walk.yaml captures/*.bin` | stůl 7, tři položky, každá má svoje jídlo z menu |
| F2: kontrola | `../../bin/predavka-server -config walk.yaml -check` | žádný řádek `CHYBA`, jedno `POZOR` (hlas je vypnutý) |
| F3: bon z pokladny | `../../bin/predavka-server -config walk.yaml > server.log 2>&1 &`<br>`../../bin/escpos-send -addr 127.0.0.1:19110 -table 12` | „tiskárna“ má další soubor v `captures/`;<br>`curl -s 127.0.0.1:18110/api/state` obsahuje stůl 12 |
| F4: špička | `../../bin/sim -url http://127.0.0.1:18110 -rate 240 -cooks -speed 20 -n 12` | skončí sám řádkem `Souhrn: objednávek 12 · chyb 0`;<br>`grep -c ERROR server.log` vypíše 0 |
| F4: tichý režim | `curl -s -XPOST 127.0.0.1:18110/api/quiet -d '{"on":true}'` | `curl -s 127.0.0.1:18110/api/state` obsahuje `"quiet":true` |
| F5: čísla a záloha | `../../bin/report -db walk.db -csv reports` | souhrn dne a soubor `reports/report-<datum>.csv` |
| Návrat k přímému tisku | `kill %2` (server)<br>`../../bin/escpos-send -addr 127.0.0.1:19110 -table 3` selže<br>`../../bin/escpos-send -addr 127.0.0.1:19111 -table 3` projde | bon dorazí na „tiskárnu“ napřímo, i když server neběží |
| F5: záloha při zastavené službě | `cp walk.db walk-backup.db`<br>`../../bin/report -db walk-backup.db` | stejná čísla jako z ostré databáze |
| F6: vyhodnocení | řádky ze souhrnu do tabulky ve fázi 6 | medián a p90 předávky, počty eskalací, špička |

Na konci `kill %1` ukončí „tiskárnu“.

Co simulace **neověří**: skutečnou pokladnu a tiskárnu, čas návratu v rukou provozního, srozumitelnost hlasu v hluku
a to, jestli personál odklikává. To jsou body fáze 3 a 4.
