# Zkouška na cílovém stroji

Poslední krok před tím, než box odjede do podniku. Dělá se doma, zabere asi hodinu a z toho čtyřicet minut běží sama.
Odpovídá na tři otázky: zvládne box špičku, mluví dost rychle a hrají dva reproduktory bez ozvěny.

> **Stav (18. 12. 2026): neprovedeno.** Čeká na cílový stroj. Výsledky patří do tabulky na konci a do tabulky „Stav“
> v README.

## Co je potřeba

- box nainstalovaný podle [`install-linux.md`](install-linux.md), s reproduktorem;
- notebook s tímto repem ve stejné síti, v repu `make build`;
- pro část C: box nainstalovaný s `-audio snapcast` a druhé zařízení se `snapclient` (druhý počítač, Raspberry Pi nebo
  telefon s Androidem a aplikací Snapcast) s vlastním reproduktorem.

Adresy níže počítají s výchozím jménem a portem (`predavka.local`, 8080). Když jméno `.local` v síti nefunguje, použij
adresu boxu.

## A. Hlas v klidu

```bash
bin/escpos-send -addr predavka.local:9100 -table 7
curl -s http://predavka.local:8080/api/stats
```

Bon se má ozvat hned. V odpovědi druhého příkazu hledej `"voice"`: `latency_ms` je doba od přijetí bonu po začátek
zvuku. **Projde, když je pod 1000.** Zopakuj třikrát s odstupem půl minuty a zapiš nejhorší hodnotu.

## B. Špička

```bash
bin/sim -url http://predavka.local:8080 -rate 120 -cooks -speed 20 -n 30
```

Pošle 30 objednávek během čtvrt hodiny (dvě za minutu, víc než dvojnásobek špičky podniku s 60 místy), simulovaní
kuchaři je berou a vaří, simulovaná obsluha vyzvedává. Po poslední objednávce počká, až je kuchyň prázdná (další chody
jdou po desetiminutové mezeře, proto to trvá), a vypíše dva řádky (čísla jsou jen ukázka):

```
Souhrn: objednávek 30 · chyb 0 · trvání 38m12s
Hlas: hlášek 96 · syntéza medián 310 ms, max 620 ms · čekání ve frontě medián 4.0 s, max 41.5 s
```

Během běhu si na boxu jednou pusť `uptime`, po doběhnutí `journalctl -u predavka --since "-1h" -p err --no-pager`.

| Co | Kde | Projde, když |
|---|---|---|
| chyby požadavků | řádek `Souhrn`, „chyb“ | 0 |
| rychlost syntézy | řádek `Hlas`, „syntéza“ | medián pod 1000 ms, maximum pod 2000 ms |
| chyby serveru | `journalctl … -p err` | žádný řádek |
| zátěž | `uptime`, první číslo za `load average` | menší než počet jader (N100 má 4) |
| zvuk | poslechem | hlášky nejsou useknuté a nepřekrývají se |

„Čekání ve frontě“ není kritérium. Ukazuje, jak dlouho hlášky čekají na sebe navzájem při mezeře 20 s; zapiš ho,
hodí se při ladění prahů v pilotu.

## C. Dva reproduktory bez ozvěny (Snapcast)

1. Box hraje přes svůj `snapclient`. Na druhém zařízení pusť `snapclient --host predavka.local` a jeho reproduktor
   postav **hned vedle** reproduktoru boxu.
2. Otevři `http://predavka.local:1780`: musí tam být oba klienti. Nastav jim stejnou hlasitost.
3. Pusť pět hlášek po půl minutě:
   `for i in 1 2 3 4 5; do bin/escpos-send -addr predavka.local:9100 -table $i; sleep 30; done`
4. Poslouchej ze dvou metrů. **Projde, když hlas zní jako jeden**, bez zdvojení a bez dozvuku.
5. Druhý reproduktor odnes do vedlejší místnosti, pusť hlášky znovu a projdi mezi místnostmi. Hlas se nesmí „honit“.

Když je slyšet ozvěna: v `http://predavka.local:1780` nastav u opožděného klienta latenci (milisekundy) a zkus to znovu.
Zapiš hodnotu, která pomohla.

Snapcast k latenci z části A přidává svůj buffer (instalátor nastavuje 400 ms). Hláška má i tak začít do vteřiny a půl
od bonu.

## D. Výpadek proudu

1. Pošli bon (`bin/escpos-send -addr predavka.local:9100 -table 9`) a nech ho na displeji stanice.
2. Vytáhni box ze zásuvky, počkej deset vteřin a zapoj ho.
3. **Projde, když** do dvou minut bez zmáčknutí tlačítka displej znovu ukazuje stůl 9 a další zkušební bon se ozve.

## Po zkoušce: smaž zkušební data

Simulace vaří dvacetkrát rychleji a server se z těch časů učí doby přípravy. Do podniku musí jít box s čistou databází,
jinak budou odhady na place nesmyslné:

```bash
sudo systemctl stop predavka && sudo rm -f /opt/predavka/predavka.db /opt/predavka/predavka.db-wal /opt/predavka/predavka.db-shm && sudo systemctl start predavka
```

## Výsledky

| Zkouška | Kritérium | Naměřeno | Projde |
|---|---|---|---|
| A. Hlas v klidu, `latency_ms` (nejhorší ze tří) | pod 1000 ms | | |
| B. Špička: chyb | 0 | | |
| B. Špička: syntéza medián / max | pod 1000 / pod 2000 ms | | |
| B. Špička: čekání ve frontě medián / max | jen zapsat | | – |
| B. Špička: chyby v `journalctl` | žádné | | |
| B. Špička: `load average` | pod počtem jader | | |
| C. Dva reproduktory vedle sebe | hlas zní jako jeden | | |
| C. Dva reproduktory v různých místnostech | hlas se nehoní | | |
| C. Latence nastavená v Snapwebu | jen zapsat | | – |
| D. Výpadek proudu | do 2 minut zpět, stav zachován | | |

Stroj (procesor, paměť), verze Ubuntu a datum zkoušky: ______________________

Vyplněnou tabulku přenes do README, tabulka „Stav“, řádky „Zkouška na cílovém stroji“.
