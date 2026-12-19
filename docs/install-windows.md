# Instalace na mini PC s Windows 11

Jeden příkaz, který jde bezpečně opakovat: nainstaluje, opraví i aktualizuje. Po něm počítač odpovídá na
`http://predavka.local:8080`, čte bony na portu 9100 a mluví do svého zvukového výstupu.

> **Stav ověření (19. 12. 2026):** server i instalátor se pro Windows překládají a kroky instalátoru jsou pokryté
> testy na falešném stroji (`go test ./cmd/install`). **Na skutečném Windows nic z toho neběželo**, žádný stroj nebyl
> k dispozici. První instalaci ber jako zkoušku: projdi kontrolní seznam v části 4 a počítej s tím, co je v části 8.

## Co je potřeba

- mini PC s Windows 11 (Home i Pro), x86-64, aspoň 8 GB RAM, **připojený kabelem**;
- účet se správcovskými právy;
- reproduktor ve zvukovém výstupu počítače, nastavený ve Windows jako výchozí zařízení;
- internet během instalace (Python, `piper-tts`, český hlas, dohromady stovky MB).

Synchronní zvuk na víc reproduktorů (Snapcast) na Windows není. Jeden reproduktor u počítače funguje bez něj.

## 1. Příprava Windows

1. V BIOSu zapni **Restore on AC Power Loss = Power On** (po výpadku proudu počítač sám naběhne).
2. V routeru počítači **rezervuj pevnou adresu**. Pokladna bude tisknout na tuhle adresu.
3. Nainstaluj Python 3 (instalátor ho potřebuje pro hlas). V příkazovém řádku:

   ```bat
   winget install -e --id Python.Python.3.12
   ```

   Nebo z python.org; nech zaškrtnutý „py launcher“.

## 2. Soubory na počítač

Na vývojovém počítači v repu:

```bash
make windows       # bin/predavka-{server,install,report}-windows-amd64.exe
```

Tři soubory `bin/predavka-*-windows-amd64.exe` zkopíruj na počítač do jedné složky (flash disk stačí).

## 3. Instalace

Otevři **Příkazový řádek jako správce** (Start, napiš `cmd`, pravým tlačítkem „Spustit jako správce“), přejdi do složky
se soubory a spusť:

```bat
predavka-install-windows-amd64.exe -dry-run
predavka-install-windows-amd64.exe -printer <adresa-tiskárny>:9100
```

První příkaz jen ukáže, co by se změnilo. Druhý nainstaluje. Bez `-printer` server bony jen čte a netiskne.

Co instalátor udělá:

| Krok | Jak |
|---|---|
| jméno stroje `predavka` | `Rename-Computer`; platí **až po restartu** |
| časové pásmo | `tzutil` (Central Europe Standard Time) |
| složka `C:\Predavka` | server, konfigurace, databáze, hlas, log |
| hlas | Python prostředí `C:\Predavka\venv` s `piper-tts`, hlas `cs_CZ-jirka-medium` |
| `config.yaml` | ze vzoru, **jen když chybí**; existující nikdy nepřepíše |
| zákaz uspávání | `powercfg`, na napájení ze sítě |
| aktualizace | aktivní hodiny 9:00–3:00, kdy Windows nesmí sám restartovat |
| firewall | příchozí TCP 8080 (displeje) a 9100 (pokladna), porty čte z konfigurace |
| start serveru | služba Windows `predavka`, start s počítačem, po pádu se sama obnoví |

Přepínače:

| Přepínač | Výchozí | Význam |
|---|---|---|
| `-start` | `service` | `service` = služba Windows; `task` = spuštění po přihlášení uživatele (viz část 5) |
| `-edition` | `auto` | `home`, `pro` nebo `auto` (zjistí se z Windows); na Pro se aktivní hodiny nastaví i jako zásada |
| `-active-hours` | `9-3` | hodiny OD-DO bez restartu kvůli aktualizacím, nejvýš 18; prázdné = nesahat |
| `-hostname` | `predavka` | prázdné = jméno neměnit |
| `-timezone` | `Central Europe Standard Time` | jméno podle `tzutil /l`; prázdné = neměnit |
| `-audio` | `play` | `play` = zvuk z tohoto počítače, `none` = bez zvuku |
| `-printer` | prázdné | adresa kuchyňské tiskárny do nové konfigurace |
| `-prefix` | `C:\Predavka` | kam instalovat |
| `-restart` | ne | restartuj server i beze změny souborů (po úpravě konfigurace) |

Po první instalaci **restartuj počítač** (nové jméno).

## 4. Kontrolní seznam po instalaci

1. Po restartu, bez přihlášení, otevři z tabletu `http://predavka.local:8080`. Když jméno nejde, zkus adresu počítače.
2. `C:\Predavka\predavka-server.exe -check -speak -config C:\Predavka\config.yaml` vypíše stav a řekne zkušební větu.
3. Vytiskni bon z pokladny: vyjede na tiskárně a objeví se na displeji kuchyně.
4. **Mluví i služba?** Kontrola v bodě 2 běží pod tvým účtem, služba běží mimo něj. Na displeji kuchyně odklikni
   jídlo z bonu jako hotové: má zaznít hláška. Když je ticho, podívej se do `C:\Predavka\predavka.log` a přejdi na
   `-start task` (část 5).
5. Vytáhni počítač ze zásuvky a zapoj ho. Do dvou minut má displej zase běžet.

## 5. Start po přihlášení místo služby

Služba běží i bez přihlášeného uživatele, ale zvuk ze služby je na Windows nejistý (neověřeno). Jistější pro zvuk je
spouštět server po přihlášení:

```bat
predavka-install-windows-amd64.exe -start task
```

Instalátor zruší službu a založí úlohu `Predavka` v Plánovači úloh. Server pak běží v okně příkazového řádku; okno
nezavírej (když se zavře, úloha server do minuty spustí znovu).

K tomu je potřeba **automatické přihlášení** po startu počítače. Nastavuje se ručně, protože se při tom zadává heslo:
nástrojem Autologon od Microsoftu (Sysinternals), nebo přes `netplwiz` (na Windows 11 je volba vidět až po vypnutí
„přihlášení jen přes Windows Hello“ v Nastavení účtů). Účtu stačí běžná práva.

Zpátky na službu: stejný příkaz s `-start service`.

## 6. Home a Pro

| | Home | Pro |
|---|---|---|
| Aktivní hodiny (bez restartu 9:00–3:00) | nastavení Windows; uživatel ho může změnit | navíc zásada, kterou Windows sám neupraví |
| Odklad aktualizací | ručně, nejvýš 5 týdnů | zásadami |
| Vzdálená správa | jen cizí nástroj | Vzdálená plocha |

Instalátor edici pozná sám. Restart mimo aktivní hodiny (3:00–9:00) zůstává možný na obou edicích.

**Pilotní počítač má Windows Home.** Restartům kvůli aktualizacím se tam nedá zabránit úplně, jen je odsunout a
přežít:

1. **Aktivní hodiny 9:00–3:00** nastaví instalátor; v té době Windows sám nerestartuje.
2. **Odložení před důležitým týdnem:** Nastavení → Windows Update → „Pozastavit aktualizace“ (po týdnech, nejvýš 5).
   Dělá se ručně; po uplynutí se aktualizace nainstalují najednou, proto je lepší pustit je ve volný den.
3. **Po restartu naběhne služba sama**, bez přihlášení (při `-start task` po automatickém přihlášení).
4. **Stav se obnoví:** rozpracované objednávky jsou v databázi `C:\Predavka\predavka.db` a po startu jsou zpátky na
   displejích. Bon, který pokladna pošle, když je počítač vypnutý, se neztratí jen tehdy, když ho pokladna tiskne
   i jinam; viz `docs/pilot-fallback.md`.

## 7. Aktualizace a nastavení

- Nová verze: zkopíruj nové soubory a spusť stejný příkaz. Instalátor nejdřív ověří konfiguraci novým serverem, potom
  starý zastaví a vymění.
- Změna `C:\Predavka\config.yaml`: po úpravě spusť `predavka-install-windows-amd64.exe -restart` (se stejným
  `-start` jako při instalaci). Instalátor konfiguraci nejdřív ověří; když je v ní chyba, server nechá běžet se starou.
- Log: `C:\Predavka\predavka.log`; po 10 MB se při startu přesune do `predavka.log.1`.

## 8. Co se může lišit (neověřeno na skutečném stroji)

- **Zvuk ze služby.** Server přehrává přes Windows (`winmm`). Jestli je slyšet i ze služby bez přihlášeného uživatele,
  ukáže až stroj. Záloha je `-start task`.
- **Hlas Piper pod Windows.** `piper-tts` pro Windows existuje a server s ním mluví stejně jako na Linuxu (česká
  písmena posílá v UTF-8), ale rychlost první věty a chování po restartu ukáže až stroj.
- **Jméno `predavka.local`.** Windows 11 má odpovídat na své jméno přes mDNS sám; když ne, displeje otevírej adresou.
- **Antivirus.** Může zpomalit první start hlasu nebo zablokovat neznámý program. Výjimka pro `C:\Predavka`.
- **Texty nástrojů.** Instalátor čte čísla, ne přeložené texty, ale výstup `sc`, `powercfg` a `reg` na českém Windows
  ověřený není. Když krok opakovaně hlásí změnu, nic se neděje; napiš to do hlášení.
- **Aktivní hodiny.** Windows je umí sám přepočítávat podle používání. Po týdnu zkontroluj v Nastavení → Windows Update.

## Odinstalace

V příkazovém řádku jako správce:

```bat
sc stop predavka
sc delete predavka
schtasks /Delete /TN Predavka /F
netsh advfirewall firewall delete rule name="Predavka 8080"
netsh advfirewall firewall delete rule name="Predavka 9100"
```

Složku `C:\Predavka` (s databází a zálohami) smaž ručně, až data nebudeš potřebovat.
