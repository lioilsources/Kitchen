# Tisk nezávislý na serveru (`predavka-relay`)

Bez relay stojí mezi pokladnou a tiskárnou `predavka-server`: když spadne, restartuje se nebo má chybu v konfiguraci,
kuchyňské bony se netisknou. `predavka-relay` je malý samostatný program, který tuhle cestu převezme:

```
pokladna ──9100──▶ predavka-relay ──────────▶ tiskárna        (bajty beze změny, oběma směry)
                        │
                        └─ kopie úlohy do fronty na disku ──▶ predavka-server (displeje, hlas)
```

- Relay bonům nerozumí. Nečte konfiguraci, menu ani regexy, takže ho chyba v nich nezastaví.
- Když server neběží, tiskne se dál. Kopie úloh čekají ve frontě na disku a server si je po startu vezme.
- Každý bon se stane objednávkou **právě jednou**, i když ho relay doručí dvakrát (server spadl dřív, než potvrdil
  převzetí). Co už převzal, má server v event logu.
- Stavové odpovědi tiskárny (došel papír, otevřené víko) se vracejí pokladně.

> **Stav (18. 12. 2026):** otestováno testy a ručně se skutečnými programy na vývojovém počítači (server zabitý
> `kill -9` uprostřed úlohy). **Se skutečnou pokladnou a tiskárnou neověřeno.** Instalátor relay zatím neinstaluje,
> kroky níže jsou ruční.

## Jak se chová

| Situace | Co se stane |
|---|---|
| všechno běží | bon se vytiskne a do vteřiny je na displejích |
| server neběží | bon se vytiskne; úloha čeká ve frontě, relay ji zkouší doručit každé 2 s |
| server naběhne | fronta se doručí v pořadí tisku; bony starší než 2 minuty se ukážou na displejích bez hlášky, bony starší než `escpos.max_job_age` (výchozí 10 minut) se jen odškrtnou a na displeje nejdou (kuchyň je dávno uvařila z papíru) |
| tiskárna neodpovídá, server běží | bon jde aspoň na displeje a do hlasu; v logu relay je chyba |
| tiskárna ani server neodpovídají | relay spojení odmítne, pokladna ohlásí chybu tisku stejně jako bez Předávky |
| pokladna drží spojení otevřené | úloha končí po 2 s ticha (`-idle-flush`), nečeká se na zavření spojení |
| server je vypnutý dlouho | fronta drží nejvýš 500 úloh a nejvýš 12 hodin (`-max-jobs`, `-max-age`); nejstarší se zahazují. Tisk tím netrpí |

Co relay **neřeší**: když neběží sám relay nebo celý box, netiskne se. Na to je
[návrat k přímému tisku](pilot-fallback.md). Relay je jeden krátký program bez konfigurace a systemd ho po pádu
do vteřiny spustí znovu.

## Zapnutí na boxu

Box je nainstalovaný podle [`install-linux.md`](install-linux.md). Mimo provoz:

```bash
# na vývojovém počítači
make linux && scp bin/predavka-relay-linux-amd64 deploy/predavka-relay.service <uživatel>@<adresa-boxu>:

# na boxu
sudo install -m 755 predavka-relay-linux-amd64 /opt/predavka/predavka-relay
sudo install -m 644 predavka-relay.service /etc/systemd/system/
sudo systemctl edit predavka-relay        # doplň dva řádky: [Service] a Environment=PRINTER=<adresa-tiskárny>:9100
```

V `/opt/predavka/config.yaml` přepni čtení bonů na relay (server pak port 9100 sám neotevírá):

```yaml
escpos:
  enabled: true
  relay: true
```

a spusť v tomhle pořadí (server musí port 9100 pustit dřív, než ho relay obsadí):

```bash
cd /opt/predavka && sudo -u predavka ./predavka-server -check -config config.yaml
sudo systemctl restart predavka
sudo systemctl enable --now predavka-relay
```

Zkouška: pošli zkušební bon, pak `sudo systemctl stop predavka`, pošli další (musí se vytisknout),
`sudo systemctl start predavka` a oba bony jsou na displeji, každý jednou.

Zpět na vestavěnou proxy: `sudo systemctl disable --now predavka-relay`, v konfiguraci `relay: false`,
`sudo systemctl restart predavka`.

## Kde co je

| Co | Kde |
|---|---|
| log | `journalctl -u predavka-relay -f` |
| fronta | `/var/lib/predavka-relay/`, jeden soubor `.job` na úlohu; prázdná složka = server má všechno |
| nastavení | přepínače v `deploy/predavka-relay.service`: `-listen`, `-printer`, `-server`, `-spool`, `-max-jobs`, `-max-age`, `-idle-flush` |
| příjem na serveru | `POST /api/ingest/escpos` ([`protocol.md`](protocol.md)) |

## Jak je to otestované

- `go test ./internal/relay`: server zabitý uprostřed úlohy, falešná tiskárna dostane celý bon; bon vytištěný při
  vypnutém serveru; po startu jsou všechny bony na displeji jednou; opakované doručení téže úlohy objednávku nezdvojí,
  ani po dalším restartu. Dále stavové odpovědi tiskárny, otevřené spojení, omezení fronty, odmítnutí úlohy.
- `go test ./internal/queue` (`TestIngestKeyMakesOrderOnce`, `TestOldBonIsShownButNotAnnounced`),
  `go test ./internal/ingest` (`TestOldJobIsAcknowledgedButNotShown`).
