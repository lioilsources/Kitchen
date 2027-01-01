# Instalace na počítač s Windows 11

Jeden příkaz, který jde bezpečně opakovat: nainstaluje, opraví i aktualizuje. Po něm počítač odpovídá na
`http://<adresa počítače>:8080`, čte bony na portu 9100 a mluví do svého zvukového výstupu.

Příkazy jsou pro **PowerShell** (výchozí okno ve Windows 11). Zkouška s telefony krok za krokem je v
[`windows-test.md`](windows-test.md).

> **Stav ověření (1. 1. 2027):** první instalace na skutečném Windows 11 Pro proběhla. Náhled i instalace prošly
> (11 kroků), služba běží a server odpovídá. **Hlas byl slyšet, ale nebylo mu rozumět:** česká písmena se cestou
> k hlasu rozpadala, protože Python četl věty v kódové stránce Windows. Opraveno ve vydání `windows-test-2`; oprava je
> pokrytá testem s napodobeným českým Windows, **na skutečném Windows ještě ověřená není**.
> Dál neověřeno: druhé spuštění beze změn, aktualizace přes starou instalaci, zvuk ze služby bez přihlášeného
> uživatele, návrat po restartu, jméno `.local`, `-start task`, tisk. Podrobnosti v části 8.

## Co je potřeba

- počítač s Windows 11 (Home i Pro), x86-64, aspoň 8 GB RAM, **připojený kabelem**;
- účet se správcovskými právy;
- reproduktor ve zvukovém výstupu počítače, nastavený ve Windows jako výchozí zařízení;
- internet během instalace (Python, `piper-tts`, český hlas, dohromady stovky MB).

Synchronní zvuk na víc reproduktorů (Snapcast) na Windows není. Jeden reproduktor u počítače funguje bez něj.

## 1. Příprava Windows

1. V BIOSu zapni **Restore on AC Power Loss = Power On** (po výpadku proudu počítač sám naběhne).
2. V routeru počítači **rezervuj pevnou adresu**. Pokladna bude tisknout na tuhle adresu a displeje ji otevírají.
3. Otevři **PowerShell jako správce**: Start, napiš `powershell`, vpravo „Spustit jako správce“.
4. Nainstaluj Python 3 (instalátor ho potřebuje pro hlas):

   ```powershell
   winget install -e --id Python.Python.3.12
   ```

   Nebo z python.org; nech zaškrtnutý „py launcher“. Potom okno zavři a otevři nové, aby Python viděl.

### PowerShell není příkazový řádek

- Program ve složce, kde právě jsi, se spouští s `.\` na začátku: `.\predavka-install-windows-amd64.exe`.
- Prázdná hodnota přepínače se píše `'""'`, například `-active-hours '""'`. Samotné `""` starší PowerShell zahodí.
- `sc` je v PowerShellu jiný příkaz. Službu ovládej přes `sc.exe` (`sc.exe stop predavka`).

## 2. Soubory na počítač

Hotový balík je u vydání na GitHubu (`predavka-windows-….zip`). Ze zdrojáků na vývojovém počítači:

```bash
make windows       # bin/predavka-{server,install,report}-windows-amd64.exe
make windows-zip   # totéž zabalené s návodem; VERSION=windows-test-2 make windows-zip pojmenuje vydání
```

Soubory se staví s `-trimpath`, takže v nich nejsou cesty z vývojového počítače. Tři soubory
`bin/predavka-*-windows-amd64.exe` zkopíruj na počítač do jedné složky.

## 3. Instalace

V PowerShellu jako správce přejdi do složky se soubory a spusť:

```powershell
.\predavka-install-windows-amd64.exe -dry-run
.\predavka-install-windows-amd64.exe -printer <adresa-tiskárny>:9100
```

První příkaz jen ukáže, co by se změnilo. Druhý nainstaluje. Bez `-printer` server bony jen čte a netiskne.
První řádek výpisu říká, které sestavení běží; když něco posíláš k posouzení, pošli výpis celý.

Co instalátor udělá:

| Krok | Jak |
|---|---|
| časové pásmo | `tzutil` (Central Europe Standard Time) |
| složka `C:\Predavka` | server, konfigurace, databáze, hlas, log |
| hlas | Python prostředí `C:\Predavka\venv` s `piper-tts`, hlas `cs_CZ-jirka-medium` |
| `config.yaml` | ze vzoru, **jen když chybí**; existující nikdy nepřepíše |
| zákaz uspávání | `powercfg`, na napájení ze sítě |
| aktualizace | aktivní hodiny 9:00–3:00, kdy Windows nesmí sám restartovat |
| firewall | příchozí TCP 8080 (displeje) a 9100 (pokladna), porty čte z konfigurace |
| start serveru | služba Windows `predavka`, start s počítačem, po pádu se sama obnoví |

Jméno počítače instalátor nemění. Displeje otevírej adresou počítače (`ipconfig`, řádek IPv4):
`http://<adresa počítače>:8080`. Jméno `http://<jméno počítače>.local:8080` může fungovat taky, telefony ho ale
neumí vždy.

Přepínače:

| Přepínač | Výchozí | Význam |
|---|---|---|
| `-start` | `service` | `service` = služba Windows; `task` = spuštění po přihlášení uživatele (viz část 5) |
| `-edition` | `auto` | `home`, `pro` nebo `auto` (zjistí se z Windows); na Pro se aktivní hodiny nastaví i jako zásada |
| `-active-hours` | `9-3` | hodiny OD-DO bez restartu kvůli aktualizacím, nejvýš 18; prázdné = nesahat |
| `-hostname` | prázdné | přejmenuje počítač (platí až po restartu); prázdné = jméno neměnit |
| `-timezone` | `Central Europe Standard Time` | jméno podle `tzutil /l`; prázdné = neměnit |
| `-audio` | `play` | `play` = zvuk z tohoto počítače, `none` = bez zvuku |
| `-printer` | prázdné | adresa kuchyňské tiskárny do nové konfigurace |
| `-prefix` | `C:\Predavka` | kam instalovat; cesta bez diakritiky |
| `-restart` | ne | restartuj server i beze změny souborů (po úpravě konfigurace) |

## 4. Kontrolní seznam po instalaci

1. Zkouška hlasu. Má zaznít srozumitelná česká věta „Zkouška hlasu. Stůl sedm, kompletní.“:

   ```powershell
   C:\Predavka\predavka-server.exe -check -speak -config C:\Predavka\config.yaml
   ```

2. Z tabletu nebo telefonu otevři `http://<adresa počítače>:8080`.
3. Vytiskni bon z pokladny: vyjede na tiskárně a objeví se na displeji kuchyně.
4. **Mluví i služba?** Kontrola v bodě 1 běží pod tvým účtem, služba běží mimo něj. Restartuj počítač, nepřihlašuj
   se a na displeji kuchyně odklikni jídlo jako hotové: má zaznít hláška. Když je ticho, podívej se do
   `C:\Predavka\predavka.log` a přejdi na `-start task` (část 5).
5. Vytáhni počítač ze zásuvky a zapoj ho. Do dvou minut má displej zase běžet.

## 5. Start po přihlášení místo služby

Služba běží i bez přihlášeného uživatele, ale zvuk ze služby je na Windows nejistý (neověřeno). Jistější pro zvuk je
spouštět server po přihlášení:

```powershell
.\predavka-install-windows-amd64.exe -start task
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

Instalátor edici pozná sám; na skutečném Windows 11 Pro ji poznal správně (1. 1. 2027), na Home zatím neběžel.
Restart mimo aktivní hodiny (3:00–9:00) zůstává možný na obou edicích.

Na Windows Home se restartům kvůli aktualizacím nedá zabránit úplně, jen je odsunout a přežít:

1. **Aktivní hodiny 9:00–3:00** nastaví instalátor; v té době Windows sám nerestartuje.
2. **Odložení před důležitým týdnem:** Nastavení → Windows Update → „Pozastavit aktualizace“ (po týdnech, nejvýš 5).
   Dělá se ručně; po uplynutí se aktualizace nainstalují najednou, proto je lepší pustit je ve volný den.
3. **Po restartu naběhne služba sama**, bez přihlášení (při `-start task` po automatickém přihlášení).
4. **Stav se obnoví:** rozpracované objednávky jsou v databázi `C:\Predavka\predavka.db` a po startu jsou zpátky na
   displejích. Bon, který pokladna pošle, když je počítač vypnutý, se neztratí jen tehdy, když ho pokladna tiskne
   i jinam; viz `docs/pilot-fallback.md`.

## 7. Aktualizace a nastavení

- **Nová verze přes starou:** rozbal nové soubory a spusť stejný příkaz jako při instalaci. Nic se neodinstalovává.
  Instalátor nejdřív ověří konfiguraci novým serverem, potom starý zastaví, vymění soubory a spustí ho znovu.
  Konfigurace, databáze, hlas i Python prostředí zůstávají. Ve výpisu má být `měním` jen u serveru, `piperd.py`
  a služby. Ruční úpravy souborů v `C:\Predavka` kromě `config.yaml` instalátor přepíše.
- **Změna `C:\Predavka\config.yaml`:** po úpravě spusť `.\predavka-install-windows-amd64.exe -restart` (se stejným
  `-start` jako při instalaci). Instalátor konfiguraci nejdřív ověří; když je v ní chyba, server nechá běžet se starou.
- **Log:** `C:\Predavka\predavka.log`; po 10 MB se při startu přesune do `predavka.log.1`. Na řádku
  `predavka-server listening` je sestavení, které běží. Co vypíše hlasový pomocník (chyba Pythonu), je tam taky.

## 8. Co je ověřeno a co ne

Na skutečném Windows 11 Pro s češtinou (1. 1. 2027, sestavení `windows-test-1`):

| Věc | Stav |
|---|---|
| Náhled `-dry-run` a instalace, všech 11 kroků | ✓ prošlo |
| Python z `winget` (nejspíš nainstalovaný mimo okno správce) | ✓ prostředí s `piper-tts` se vytvořilo |
| Stažení hlasu, kontrola konfigurace, služba běží, server odpovídá | ✓ prošlo |
| Rozpoznání edice (Pro) a nastavení aktivních hodin | ✓ prošlo |
| Hlas | ✗ slyšet byl, rozumět mu nebylo; oprava ve `windows-test-2` **na Windows neověřena** |

Neověřeno na skutečném stroji:

- **Oprava hlasu.** Server teď spouští Python s `-X utf8` a `piperd.py` si kódování nastavuje sám. Test to ověřuje
  na napodobeném českém Windows (`go test ./internal/tts`), ne na skutečném.
- **Druhé spuštění beze změn.** Instalátor čte čísla, ne přeložené texty, ale jestli na českém Windows každý krok
  pozná hotový stav (`sc`, `powercfg`, `reg`, `netsh`), ukáže až druhé spuštění. Když krok opakovaně hlásí změnu,
  nic se neděje; pošli výpis.
- **Aktualizace přes starou instalaci** (zastavení služby, výměna souborů, start).
- **Zvuk ze služby.** Server přehrává přes Windows (`winmm`). Jestli je slyšet i ze služby bez přihlášeného uživatele,
  ukáže až stroj. Záloha je `-start task`.
- **Návrat po restartu a po výpadku proudu.**
- **Jméno `<jméno počítače>.local`.** Windows 11 má odpovídat na své jméno přes mDNS sám; displeje raději otevírej
  adresou.
- **Antivirus.** Může zpomalit první start hlasu nebo zablokovat neznámý program. Výjimka pro `C:\Predavka`.
- **Aktivní hodiny.** Windows je umí sám přepočítávat podle používání. Po týdnu zkontroluj v Nastavení → Windows Update.
- **Windows Home**, `-start task`, přejmenování počítače (`-hostname`) a tisk přes skutečnou tiskárnu.

## Odinstalace

V PowerShellu jako správce (chyby u toho, co neexistuje, nevadí):

```powershell
sc.exe stop predavka
sc.exe delete predavka
schtasks /Delete /TN Predavka /F
netsh advfirewall firewall delete rule name="Predavka 8080"
netsh advfirewall firewall delete rule name="Predavka 9100"
```

Složku `C:\Predavka` (s databází a zálohami) smaž ručně, až data nebudeš potřebovat.
