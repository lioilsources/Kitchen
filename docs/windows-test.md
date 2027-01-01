# Předávka: zkouška na Windows 11 a dvou telefonech

Testovací sestavení `windows-test-2`. Stačí na zkoušku doma, tiskárna není potřeba.

**Co je nové proti testu 1:** první instalace na skutečném Windows 11 prošla, ale hlasu nebylo rozumět. Česká
písmena se cestou k hlasu rozpadala; tohle sestavení to opravuje. Oprava je ověřená jen testem, na Windows ještě ne.
Jméno počítače už instalátor nemění, přepínač `-hostname` není potřeba.

**Potřebuješ:** počítač s Windows 11 (Intel nebo AMD) se správcovským účtem a reproduktorem, internet během
instalace, dva telefony na stejné Wi-Fi (ne na síti pro hosty).

Všechny příkazy jsou pro **PowerShell spuštěný jako správce**: Start, napiš `powershell`, vpravo
**Spustit jako správce**.

## A. Máš už test 1: aktualizace (asi 5 minut)

Nic neodinstalovávej. Python, hlas, nastavení i data zůstanou.

1. Stáhni `predavka-windows-test-2.zip`. Klikni na něj pravým tlačítkem, **Vlastnosti**, zaškrtni **Odblokovat**, OK.
   Pak pravým tlačítkem **Extrahovat vše** a potvrď. Vznikne složka `predavka-windows-test-2` ve Stažených.
2. V PowerShellu jako správce:

   ```powershell
   cd $HOME\Downloads\predavka-windows-test-2
   .\predavka-install-windows-amd64.exe
   ```

   Na prvním řádku má být `sestavení windows-test-2`. Když tam není, spouštíš starý soubor.
   U serveru, `piperd.py` a služby má být `měním`, u ostatních řádků `v pořádku`. Ruční úpravu
   `C:\Predavka\piperd.py` instalátor přepíše, tak to má být. **Výpis pošli celý**, i když všechno projde.
3. Zkouška hlasu. Má zaznít srozumitelně „Zkouška hlasu. Stůl sedm, kompletní.“:

   ```powershell
   C:\Predavka\predavka-server.exe -check -speak -config C:\Predavka\config.yaml
   ```

4. Pokračuj částí C.

## B. Nová instalace (asi 20 minut)

1. Stáhni `predavka-windows-test-2.zip`. Klikni na něj pravým tlačítkem, **Vlastnosti**, zaškrtni **Odblokovat**, OK.
   Pak pravým tlačítkem **Extrahovat vše** a potvrď. Vznikne složka `predavka-windows-test-2` ve Stažených.
2. V PowerShellu jako správce nainstaluj Python (potřebuje ho hlas):

   ```powershell
   winget install -e --id Python.Python.3.12
   ```

3. Okno zavři a otevři nové, zase jako správce. Zkouška nanečisto, nic nemění:

   ```powershell
   cd $HOME\Downloads\predavka-windows-test-2
   .\predavka-install-windows-amd64.exe -dry-run
   ```

   Když skončí řádkem `CHYBA`, dál nechoď a pošli výpis.
4. Instalace. Stahuje český hlas, může to trvat několik minut:

   ```powershell
   .\predavka-install-windows-amd64.exe
   ```

   Vypne uspávání, nastaví časové pásmo a hodiny bez restartů, povolí porty 8080 a 9100 ve firewallu a spustí
   Předávku jako službu. Jméno počítače nechá být.
5. Zkouška hlasu, má zaznít srozumitelná česká věta:

   ```powershell
   C:\Predavka\predavka-server.exe -check -speak -config C:\Predavka\config.yaml
   ```

6. Na tomtéž počítači otevři v prohlížeči `http://localhost:8080`. Má se ukázat rozcestník Předávky.

## C. Telefony

Zjisti adresu počítače, řádek **IPv4**:

```powershell
ipconfig
```

Na telefonech nic neinstaluj, stačí prohlížeč. Místo `ADRESA` napiš číslo z `ipconfig`.

| Telefon | Role | Adresa |
|---|---|---|
| iPhone | obsluha | `http://ADRESA:8080/tablet.html` |
| Android | kuchyň, stanice Gril | `http://ADRESA:8080/kitchen.html?station=gril` |

Hlas jde z počítače, ne z telefonů. Mezi dvěma hláškami je pauza asi 20 sekund, takže když klikáš rychle, hláška
přijde se zpožděním.

## D. Test

| # | Udělej | Má se stát | OK? |
|---|---|---|---|
| 1 | iPhone: stůl `7`, přidej jeden **Řízek**, **Odeslat do kuchyně** | počítač řekne „Stůl sedm: jeden řízek.“, na Androidu se objeví lístek | |
| 2 | Android: klepni na lístek | lístek přejde na vaření s odhadem času | |
| 3 | Android: klepni podruhé | jídlo je hotové, počítač řekne „Stůl sedm, kompletní.“ | |
| 4 | Android: klepni potřetí | nestane se nic, hotové jídlo kuchař neodklikne | |
| 5 | iPhone: otevři `http://ADRESA:8080/pass.html`, u stolu 7 **Vyzvednuto** | stůl zmizí, na Androidu lístek taky | |
| 6 | iPhone: objednej 2× Řízek a 1× Tatarák pro stůl `3` | Android (Gril) ukáže jen řízky, tatarák patří studené | |
| 7 | Android: vypni Wi-Fi, počkej půl minuty, zapni | ukáže ztracené spojení, pak se samo vrátí | |
| 8 | Nech rozpracovanou objednávku a restartuj počítač. **Nepřihlašuj se.** | do pár minut telefony zase běží a objednávka tam je | |
| 9 | Pořád bez přihlášení odešli novou objednávku | ozve se hlas | |

## E. Když něco nejde

- **Program je zablokovaný:** „Další informace“, „Přesto spustit“.
- **`predavka-install-windows-amd64.exe` není rozpoznán:** v PowerShellu musí být na začátku `.\` a musíš být ve
  složce se soubory (`cd`).
- **Hlasu zase není rozumět:** pošli `C:\Predavka\predavka.log` a výpis instalátoru.
- **Telefon stránku neotevře, na počítači funguje:** jiná Wi-Fi, síť pro hosty, nebo `https` místo `http`.
  Zkontroluj adresu z `ipconfig`.
- **Ticho v bodě 9:** služba nemá přístup ke zvuku. Spusť ve složce se soubory a pak se přihlas:

  ```powershell
  .\predavka-install-windows-amd64.exe -start task
  ```

- **Cokoli jiného:** pošli výpis z okna a soubor `C:\Predavka\predavka.log`.

Zapiš si, který bod prošel a který ne.

## F. Odinstalace

V PowerShellu jako správce (chyby u toho, co neexistuje, nevadí). Pozor, v PowerShellu se píše `sc.exe`, ne `sc`:

```powershell
sc.exe stop predavka
sc.exe delete predavka
schtasks /Delete /TN Predavka /F
netsh advfirewall firewall delete rule name="Predavka 8080"
netsh advfirewall firewall delete rule name="Predavka 9100"
```

Potom smaž složku `C:\Predavka` a rozbalené složky ve Stažených.
