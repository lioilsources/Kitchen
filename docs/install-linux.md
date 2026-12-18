# Instalace na mini PC (Ubuntu Server)

Jeden příkaz, který jde bezpečně opakovat: nainstaluje, opraví i aktualizuje. Po něm box odpovídá na
`http://predavka.local:8080`, čte bony na portu 9100 a mluví.

> **Stav ověření (18. 12. 2026):** kroky instalátoru jsou pokryté testy na falešném stroji (`go test ./cmd/install`).
> **Na čistém fyzickém stroji postup ověřený není**, žádný linuxový stroj nebyl k dispozici. První skutečnou instalaci
> ber jako zkoušku a projdi kontrolní seznam v části 4. Co se nejvíc může lišit, je v části 8.

## Co je potřeba

- mini PC s procesorem x86-64 (např. N100), aspoň 4 GB RAM a 16 GB disku, **připojený kabelem** (ne Wi-Fi);
- monitor a klávesnice na první spuštění, potom už stačí SSH;
- USB flash disk s instalací **Ubuntu Server LTS** (24.04 nebo novější);
- reproduktor do zvukového výstupu boxu nebo USB zvuková karta;
- internet během instalace (balíčky systému, `piper-tts`, český hlas, dohromady stovky MB).

## 1. Ubuntu Server

1. V BIOSu zapni **Restore on AC Power Loss = Power On** (po výpadku proudu box sám naběhne) a start z USB.
2. Projdi instalátor Ubuntu: síť přes DHCP, celý disk, jeden uživatel pro správu, zaškrtni **Install OpenSSH server**.
   Žádné další balíčky nevybírej.
3. Po restartu se přihlas a zjisti adresu boxu: `hostname -I`.
4. V routeru boxu **rezervuj pevnou adresu** (DHCP reservation). Pokladna bude tisknout na tuhle adresu; jméno
   `predavka.local` je pro displeje, pokladny ho často neumí.

## 2. Soubory na box

Na vývojovém počítači v repu:

```bash
make linux
scp bin/predavka-*-linux-amd64 <uživatel>@<adresa-boxu>:
```

Jsou to tři soubory: server, instalátor a `predavka-report` (měření pilotu). Bez sítě mezi počítači je stačí přenést
na USB disku. Instalátor hledá server vedle sebe; nástroj pro měření nainstaluje, když ho tam najde také.

## 3. Instalace

```bash
sudo ./predavka-install-linux-amd64
```

Nejdřív si můžeš nechat vypsat, co by se změnilo, bez práv správce a beze změn: `./predavka-install-linux-amd64 -dry-run`.

| Volba | Výchozí | K čemu |
|---|---|---|
| `-printer <adresa>:9100` | prázdné | kuchyňská tiskárna do nové konfigurace; bez ní se bony čtou, ale netisknou |
| `-audio play\|snapcast\|none` | `play` | `play` = zvukový výstup boxu; `snapcast` = synchronní síťové reproduktory (část 7) |
| `-hostname <jméno>` | `predavka` | box pak odpovídá na `<jméno>.local`; prázdné = jméno neměnit |
| `-timezone <pásmo>` | `Europe/Prague` | podle místního času se dělí dny v měření pilotu; prázdné = neměnit |
| `-voice <hlas>` | `cs_CZ-jirka-medium` | hlas Piper, stáhne se z úložiště piper-voices |
| `-bin <soubor>` | vedle instalátoru | jiný soubor serveru |
| `-prefix <adresář>` | `/opt/predavka` | kam instalovat |

Co instalátor dělá. Každý krok se nejdřív podívá na stroj a mění jen to, co nesedí:

| Krok | Stav po něm |
|---|---|
| balíčky systému | `avahi-daemon` (jméno `.local`), `python3-venv`, `alsa-utils`, `ca-certificates`; se Snapcastem `snapserver`, `snapclient` |
| jméno stroje | `hostnamectl` a řádek `127.0.1.1` v `/etc/hosts` |
| časové pásmo | `timedatectl set-timezone` |
| účet služby | systémový účet `predavka` ve skupině `audio`, bez přihlášení |
| adresář | `/opt/predavka` (vlastní ho účet služby, je v něm i databáze) a `voices/` |
| server, `piperd.py`, `predavka-report` | nahradí se, jen když se liší obsah |
| hlas | `venv` s `piper-tts`, model `.onnx` a `.onnx.json` |
| konfigurace | `config.yaml` ze vzoru `docs/config.example.yaml`, **jen když chybí**; existující se nikdy nepřepíše |
| služba | `/etc/systemd/system/predavka.service`, spouští se po startu, po pádu se sama obnoví |
| zákaz uspávání | `sleep`, `suspend`, `hibernate` a `hybrid-sleep` jsou zakázané |
| firewall | jen když je `ufw` zapnutý: povolí porty z konfigurace (8080 a 9100) |
| spuštění | nejdřív `predavka-server -check` pod účtem služby; když neprojde, **službu nerestartuje** a vypíše důvod |

Na konci počká, až server odpoví na `/healthz`, a vypíše adresu displejů. Když některý krok selže (třeba vypadne
internet při stahování hlasu), oprav příčinu a pusť stejný příkaz znovu; hotové kroky přeskočí.

## 4. Kontrolní seznam po instalaci

- [ ] Z telefonu ve stejné síti se otevře `http://predavka.local:8080`. Když ne, zkus adresu boxu místo jména.
- [ ] `cd /opt/predavka && sudo -u predavka ./predavka-server -check -config config.yaml -speak` skončí bez `CHYBA`
      a z reproduktoru zazní zkušební věta. Hlasitost: `alsamixer`.
- [ ] Zkušební bon z notebooku: `go run ./tools/escpos-send -addr <adresa-boxu>:9100 -table 7`. Objednávka se objeví
      na displeji, zazní hláška a s nastavenou tiskárnou se bon vytiskne.
- [ ] `sudo reboot`: do dvou minut po startu běží všechno samo (`systemctl status predavka`).
- [ ] Vytáhni box ze zásuvky a zapoj ho zpátky: naběhne bez zmáčknutí tlačítka.

Než box odjede do podniku, projdi s ním [zkoušku na cílovém stroji](target-machine-test.md): hlas, špička, dva
reproduktory, výpadek proudu.

## 5. Nastavení pro podnik

1. Uprav `/opt/predavka/config.yaml`: stanice, menu (názvy z bonu do `aliases`), `escpos.forward` = adresa tiskárny.
2. Zkontroluj: `cd /opt/predavka && sudo -u predavka ./predavka-server -check -config config.yaml`.
3. Použij: `sudo systemctl restart predavka`.
4. V pokladně nastav kuchyňskou tiskárnu na adresu boxu, port 9100.
5. Displeje: prohlížeč nebo aplikace na `http://predavka.local:8080` (plac `/floor.html`, stanice
   `/kitchen.html?station=<id>`, předávka `/pass.html`).

Log: `journalctl -u predavka -f`. Databáze: `/opt/predavka/predavka.db` (záloha = kopie souboru při zastavené službě).

## 6. Aktualizace

Zkopíruj na box nové soubory a pusť stejný příkaz. Vymění se jen to, co se změnilo, a služba se restartuje. Restart
trvá pár vteřin a po tu dobu se netiskne, takže aktualizuj mimo provoz.

## 7. Snapcast (víc reproduktorů)

`sudo ./predavka-install-linux-amd64 -audio snapcast` navíc:

- vytvoří rouru `/run/predavka/snapfifo` (přes `/etc/tmpfiles.d/predavka.conf`, takže vznikne po každém startu);
- nastaví `/etc/snapserver.conf` na jeden stream z té roury (původní soubor uloží jako `snapserver.conf.orig`);
- spustí `snapclient` pro reproduktor připojený přímo k boxu.

Platí jen pro novou konfiguraci. V existujícím `config.yaml` nastav `tts.output: snapfifo` a
`tts.snap_fifo: /run/predavka/snapfifo` ručně. Další reproduktory a zkouška ozvěny: `deploy/snapcast.md`.

## 8. Co se může lišit (neověřeno na skutečném stroji)

| Místo | Co zkontrolovat |
|---|---|
| Snapcast | Účet a přepínače balíčku se mezi verzemi liší (`snapserver` / `_snapserver`, `/etc/default/snapclient`). Když po instalaci není slyšet nic: `systemctl status snapserver snapclient` a `ls -l /run/predavka/snapfifo` (má patřit `predavka:audio`, práva `prw-rw----`). |
| Zvuk `play` | Server přehrává přes `aplay` na výchozí kartu ALSA. Když má box víc výstupů (HDMI a jack), zvol kartu v `/etc/asound.conf` nebo dej do konfigurace `play_cmd: ["aplay", "-q", "-D", "plughw:<karta>"]`; seznam karet: `aplay -l`. |
| `predavka.local` | Jména `.local` umí iPhone, macOS, Linux a novější Android. Starší Android a některé televize ne; tam zadej adresu boxu. |
| Automatické aktualizace | Ubuntu Server instaluje bezpečnostní opravy sám, ale sám se nerestartuje. Restart po aktualizaci jádra udělej ručně mimo provoz. |

## Odinstalace

```bash
sudo systemctl disable --now predavka
sudo rm /etc/systemd/system/predavka.service && sudo systemctl daemon-reload
sudo systemctl unmask sleep.target suspend.target hibernate.target hybrid-sleep.target
sudo rm -r /opt/predavka        # smaže i databázi a konfiguraci
sudo userdel predavka
```
