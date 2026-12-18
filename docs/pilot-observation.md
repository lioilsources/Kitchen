# Pozorování pilotu — šablona

Podnik: ______  Datum: ______  Směna (od–do): ______  Pozoroval: ______

## Provoz
| | Hodnota |
|---|---|
| Míst k sezení | |
| Kuchařů / stanic (jaké) | |
| Obsluha na place | |
| Expeditor? (kdo stojí na předávce) | |
| Pokladna (značka, verze, má API?) | |
| Bonovací tiskárna (model, síť/USB, IP) | |
| Kódová stránka bonu (viz „Vzorek bonu“ níže) | |
| Wi-Fi v kuchyni (signál, kdo ji spravuje) | |

## Průtok (čárkovat po 15 min)
| Čas | Objednávek | Položek | Kolikrát obsluha přišla do kuchyně se ptát | Kolikrát se křičelo přes pult |
|---|---|---|---|---|
| | | | | |

## Předávka
- Jak dlouho leží hotové jídlo, než si ho obsluha vezme? (stopky na 10 talířů): ______
- Co se stane, když leží dlouho? (ohřívá se, vrací, nic): ______
- Jak se dnes volá obsluha? (zvonek, křik, nic): ______
- Hluk na předávce / v kuchyni (dB, aplikace v mobilu): ______ / ______

## Chody
- Servíruje se po chodech? Kdo rozhoduje, kdy začít hlavní? ______
- Typická mezera předkrm → hlavní: ______

## Menu a doby přípravy (od šéfkuchaře)
| Položka (jak je na bonu) | Stanice | Typicky (min) | Ve špičce (min) | Poznámka |
|---|---|---|---|---|
| | | | | |

→ přepsat do `config.yaml` (`menu:`), `prep` = typicky, `prep_p90` = ve špičce.

## Vzorek bonu
Přiložit foto bonu a surová data. Postup (notebook ve stejné síti jako pokladna, podrobně `docs/spikes/02-escpos.md`):

1. `go run ./tools/escpos-capture -forward <ip-tiskárny>:9100` — notebook se tváří jako tiskárna, bon se vytiskne jako vždy
   a surová data se uloží do `run/captures/`. Bez `-forward` se jen ukládá a netiskne.
2. V pokladně dočasně přepsat adresu kuchyňské tiskárny na adresu notebooku a poslat **zkušební objednávku** (aspoň dvě
   položky, jedna s poznámkou, ideálně dva chody). Potom adresu vrátit.
3. `go run ./tools/escpos-parse -config config.yaml run/captures/*.bin` — ukáže stůl, položky a názvy, které nejsou v menu.
   Když je bon obrázek nebo vyjdou nesmysly: zkusit `-charset cp1250`, `-raw`, případně upravit regexy v konfiguraci.
4. `go run ./tools/escpos-parse -config config.yaml -add <jmeno> run/captures/<soubor>.bin` — uloží vzorek jako test
   parseru; `go test ./internal/ingest/escpos` ho pak hlídá. Repo je veřejné: vzorek jen ze zkušební objednávky,
   bez jména podniku a obsluhy.

| | Hodnota |
|---|---|
| Bon je text / obrázek | |
| Kódová stránka | |
| Názvy na bonu, které nejsou v menu | |

## Rozhodnutí
- [ ] Ingest: API pokladny / ESC/POS proxy / tablet
- [ ] Kde bude reproduktor (mimo páru), kolik zřetězených
- [ ] Kde bude displej na place (vzdálenost čtení)
- [ ] Bump bar nebo dotyk
