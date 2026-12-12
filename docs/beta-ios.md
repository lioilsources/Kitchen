# Run-book: beta test na iPadu a iPhonu

Ostrý test Předávky s reálným menu pražské restaurace. Mac je server i reproduktor. iPad běží v aplikaci
Předávka z TestFlightu (nebo v Safari), iPhone zadává objednávky v Safari. Všechno běží na jedné Wi-Fi a nic nejde do cloudu.

## Co je potřeba

| Zařízení | Role | Stránka |
|---|---|---|
| Mac (MacBook) | server, hlas (`say` Zuzana), předávka | `pass.html` |
| iPhone | číšník: zadává objednávky | `tablet.html` |
| iPad | kuchař: fronta stanice, bump tapnutím | aplikace z TestFlightu, režim Kuchyň (záloha: `kitchen.html?station=teple`) |
| další telefon / tablet (volitelně) | plac: co a kdy dorazí | `floor.html` |

Všechna zařízení musí být na stejné Wi-Fi. Hostovská síť, která izoluje klienty, nefunguje, a hotspot
z iPhonu většinou ano. Mac by měl být na nabíječce.

## 1. Příprava (den předem, asi 15 min)

```bash
git switch main && git pull                # menu + 646 fotek
make build && go test ./internal/config/
```

Vyber restauraci (`menus/praha/*.yaml`, tabulka v README). Na první test se hodí menší menu:

- U Matěje (20 jídel)
- Pivovar U Supa (27)
- Gran Fierro (27)

Každá stanice v kuchyni potřebuje svůj iPad, nebo se iPad během testu přepíná mezi stanicemi. Stanice jsou:
`gril`, `teple`, `studena` a `dezert`.

Na iPadu a iPhonu nastav:

1. Nastavení → Displej a jas → Uzamknutí → **Nikdy**, aby displej nezhasínal.
2. Nastavení → Zvuky → ztlumit, protože hlas jde z Macu.
3. iPad: nainstaluj z TestFlightu aktuální build displeje. Build se dělá z `main` workflowem Release iOS
   (tag `v*` nebo ručně v Actions).
4. Volitelně: Nastavení → Zpřístupnění → Asistovaný přístup. Displej pak zůstane v aplikaci nebo v Safari
   a nejde omylem zavřít (spustíš ho trojklikem bočního tlačítka).

## 2. Start (v den testu)

```bash
make run CONFIG=menus/praha/u-supa.yaml     # server na :8088; data v u-supa.db
caffeinate -dis &                            # Mac neusne; víko nech otevřené
ipconfig getifaddr en0                       # IP Macu → dál jako <IP>
```

- macOS se při prvním spuštění zeptá na příchozí spojení: **Povolit**. Když dialog nepřišel, zkontroluj
  Nastavení systému → Síť → Firewall.
- Na Macu otevři `http://localhost:8088/pass.html` a pusť zvuk naplno.
- Na iPhonu otevři v Safari `http://<IP>:8088/tablet.html`, pak Sdílet → **Přidat na plochu**.
- Na iPadu spusť aplikaci. Při prvním spuštění se zeptá na **místní síť**: **Povolit**. Bez toho se
  na Mac nepřipojí. Pak nastav adresu serveru `http://<IP>:8088`, režim **Kuchyň** a stanici. Nastavení
  otevřeš i později dlouhým stiskem na název nahoře.
- Záloha bez aplikace: na iPadu otevři v Safari `http://<IP>:8088/kitchen.html?station=teple`.
  Seznam všech stanic je na `http://<IP>:8088/`.

**Kontrola, že vše běží (2 min):**

1. Tečka vpravo nahoře je zelená na všech zařízeních.
2. iPhone: stůl `1`, jedno jídlo, **Odeslat do kuchyně** → jídlo se objeví na iPadu a Mac ho nahlas ohlásí.
3. iPad: tapni lístek (převzato), tapni znovu (hotovo) → na Macu se stůl ukáže jako hotový.
4. Mac: klepni na stůl (vyzvednuto).
5. Testovací data smaž: zastav server (Ctrl+C), `rm u-supa.db*`, a spusť server znovu.

## 3. Průběh testu

Doporučený scénář je 30–45 minut se 2–4 lidmi:

| Blok | Co dělat | Co sledovat |
|---|---|---|
| Rozjezd (10 min) | 3–4 stoly po jednom, předkrm + hlavní | jestli hlas stačí přes hluk, čitelnost iPadu na 1 m |
| Chody | stůl s předkrmem a hlavním: hlavní čeká v HOLD, pak auto fire nebo ruční **Fire** | že hlavní nepustí dřív |
| Špička (15 min) | 8–10 stolů rychle za sebou, úpravy („bez cibule“) | fronta na iPadu, ETA na placu, zda kuchař stíhá tapat |
| Zapomenuté jídlo | nech hotové jídlo ležet 5+ min | že si samo řekne o vyzvednutí (eskalace) |
| Výpadek | vypni Wi-Fi na iPadu na 30 s a zapni | „Spojení ztraceno“ a samo obnovení bez reloadu |
| Restart | Ctrl+C a znovu `make run …` uprostřed provozu | že se stav vrátí (event log) |

Chyby a postřehy zapisuj hned, s časem a zařízením. Jako šablona poslouží `docs/pilot-observation.md`.
Screenshot na iPadu nebo iPhonu: boční tlačítko + zvýšení hlasitosti.

## 4. Konec a vyhodnocení

- Ctrl+C na serveru a `kill %1` (caffeinate).
- `u-supa.db` si nech: obsahuje celý průběh (události, naměřené doby přípravy).
  Pro další kolo ji přesuň stranou, aby se nemíchala data.
- Nastavení → **Doby přípravy** (`admin.html`) ukáže, co se systém naučil z reálných časů.
- Výsledky (co bolelo, co chybí) zapiš do issue nebo do `docs/`.

## Když něco nejde

| Problém | Řešení |
|---|---|
| Aplikace na iPadu se nepřipojí | Nastavení → Soukromí → Místní síť → Předávka zapnout; adresa včetně `:8088` |
| iPad/iPhone stránku neotevře | stejná Wi-Fi? firewall na Macu? zkus `http://<IP>:8088/` v Safari; hostovská síť izoluje klienty → hotspot |
| IP se změnila (Mac se přepojil) | `ipconfig getifaddr en0`, zástupce na ploše vytvoř znovu |
| Nemluví | Mac není ztlumený? Tichý režim na `pass.html` vypnutý? |
| Fotky chybí, jen emoji | je stažený aktuální `main`? `ls art/praha | wc -l` má dát 647 (646 fotek + README) |
| Displej zhasíná | Uzamknutí → Nikdy, nebo Asistovaný přístup |
| Divný stav po testu | zastav server, smaž `<restaurace>.db*`, spusť znovu |

## Známá omezení beta testu

- Aplikace umí jen displeje (Kuchyň, Předávka, Plac), objednávky se zadávají v Safari. Webové stránky
  zatím nemají manifest pro celoobrazový režim.
- Hlas jde jen z Macu. Snapcast a reproduktory v kuchyni přijdou až na N100 (`deploy/snapcast.md`).
- Bony z pokladny tento test nepoužívá. Objednávky zadává iPhone, ESC/POS proxy na :9100 běží naprázdno.
- Fotky jídel generovala AI (FLUX.1-schnell). Nejsou to fotky z restaurace a mohou se od skutečného talíře lišit.
