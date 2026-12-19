# Spike 4 — Předávka na Windows 11

Datum: 2026-12-18. Jediný mini PC pro pilot má Windows 11. Otázka: provozovat Předávku přímo na Windows, nebo na
stroj dát Linux? Tohle je jen zpráva; služba pro Windows se nedělá, dokud nepadne rozhodnutí.

> **Rozhodnuto 19. 12. 2026: Windows nativně, jeden reproduktor u počítače.** Služba a instalátor jsou hotové, postup je
> v [`docs/install-windows.md`](../install-windows.md). Zpráva níž zůstává jako podklad rozhodnutí.

**Co je ověřeno a co ne:** sestavení pro Windows je ověřené příkazem na vývojovém Macu. Všechno ostatní je rozbor
kódu a dokumentace cizích projektů. **Na stroji s Windows nebylo spuštěno nic**, žádný nebyl k dispozici.

## Doporučení

**Dát na mini PC Ubuntu Server a nainstalovat podle [`docs/install-linux.md`](../install-linux.md).** Když má Windows
na stroji zůstat, nainstalovat Ubuntu na externí SSD a startovat z něj; vnitřní disk zůstane nedotčený.

Důvody, podle váhy:

1. **Restart po aktualizaci uprostřed provozu.** Windows 11 se po aktualizaci restartuje sám. V edici Home to jde jen
   odkládat (aktivní hodiny nejvýš 18 h denně, pozastavení aktualizací nejvýš 5 týdnů). Když box stojí nebo se
   restartuje, pokladna netiskne bony. Na Linuxu se systém sám nerestartuje.
2. **Synchronní reproduktory.** Snapcast vydává pro Windows jen klienta, server ne. Varianta s víc reproduktory
   (předávka a kuchyň) by na Windows potřebovala druhé zařízení s Linuxem nebo WSL2.
3. **Všechno, co je hotové a otestované, je pro Linux:** instalátor, jednotka systemd, zákaz uspávání, jméno `.local`.
   Pro Windows by vzniklo znovu a bez stroje to nejde vyzkoušet.
4. Server samotný na Windows poběží (viz níže). Práce navíc je kolem něj: služba, zvuk, instalace, zkouška.

Odhad práce pro Windows jako plnohodnotný cíl: služba a instalátor 2–3 dny, zvukový výstup 1 den, zkouška na stroji
s Olinem 1 den. A i pak zůstanou body 1 a 2.

## Zjištění po oblastech

| Oblast | Stav | Podrobnosti |
|---|---|---|
| Sestavení `GOOS=windows` | ✓ ověřeno | Server i nástroje se sestaví bez CGO; `go vet` pro Windows je čistý. |
| Hlas Piper | pravděpodobně ano, neověřeno | `piper-tts` má na PyPI kolo pro `win_amd64`. `piperd.py` je čistý Python a se serverem mluví přes stdin a stdout. |
| Přehrání zvuku | potřebuje přehrávač, neověřeno | `output: play` spouští vnější příkaz (výchozí `aplay`, ten na Windows není). Šlo by `ffplay` nebo `mpv` přes `play_cmd`. Start procesu pro každou větu přidá latenci; lepší je zvuk přímo z Go (WASAPI), a to je nový kód. |
| Snapcast | server **ne** | Ve vydáních Snapcastu je pro Windows jen `snapclient`. `output: snapfifo` navíc píše do pojmenované roury, která na Windows v této podobě není. |
| Běh jako služba | chybí, jde doplnit | Tři cesty: vlastní služba přes `golang.org/x/sys/windows/svc`, obal WinSW nebo NSSM, nebo Plánovač úloh „při spuštění“. Služba běží mimo přihlášenou relaci; jestli z ní spolehlivě hraje zvuk, je potřeba vyzkoušet. Jistější je automatické přihlášení a úloha „při přihlášení“. |
| Uspávání | jde vypnout | `powercfg /change standby-timeout-ac 0`, `powercfg /change hibernate-timeout-ac 0`, `powercfg /hibernate off`; v BIOSu zapnutí po výpadku proudu. |
| Restarty po aktualizacích | **riziko** | Viz doporučení, bod 1. V edici Pro jde zásadami zakázat restart s přihlášeným uživatelem; jestli tytéž hodnoty v registru platí v edici Home, není ověřeno. Na čtyři týdny pilotu by stačilo pozastavit aktualizace na 5 týdnů, je to ale ruční krok, na který se nesmí zapomenout. |
| Firewall | jde nastavit | Dvě příchozí pravidla TCP: port tisku (9100) a port displejů. Síť musí být označená jako soukromá. `netsh advfirewall firewall add rule name="Predavka tisk" dir=in action=allow protocol=TCP localport=9100`, totéž pro port displejů. |
| Port displejů | pozor na číslo | Vzorová konfigurace pro provoz má `listen: ":8080"`, vývojová `:8088`. Pravidlo firewallu musí odpovídat tomu, co je v `config.yaml`. |
| Jméno `predavka.local` | asi ano, neověřeno | Windows 10 a 11 odpovídají na mDNS pod jménem počítače. Stroj by se přejmenoval na `predavka`. Zprávy z praxe se rozcházejí, proto mít v záloze pevnou adresu. |
| Antivirus | možná výjimka | Nepodepsaný `.exe` naslouchající na síti může Defender zdržet nebo zablokovat; výjimka pro složku instalace. |
| Instalace | chybí | `predavka-install` je jen pro Linux (`apt`, `systemd`). Pro Windows by vznikl vlastní postup v PowerShellu nebo instalátor. |

## Jak zopakovat ověřenou část

```bash
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -o /tmp/predavka-win/ ./cmd/server ./tools/sim ./tools/escpos-send ./tools/escpos-capture ./tools/escpos-parse
GOOS=windows GOARCH=amd64 go vet ./...
```

Výsledek 18. 12. 2026 (Go 1.26.0): všechno se sestavilo, `server.exe` má 18 MB (PE32+, x86-64), `go vet` bez nálezů.

## Kdyby padlo rozhodnutí pro Windows

Nejmenší použitelná sestava, v tomto pořadí:

1. Na stroji vyzkoušet server ručně: Python, `pip install piper-tts`, hlas, `engine: piperd`, `output: play` s `ffplay`.
   Změřit `voice_latency_ms` v `GET /api/stats`.
2. Zvukový výstup přímo z Go, aby se pro každou větu nespouštěl proces.
3. Spouštění po startu (úloha „při přihlášení“ a automatické přihlášení), `powercfg`, pravidla firewallu, přejmenování
   stroje. Všechno jedním skriptem, který jde opakovat, stejně jako na Linuxu.
4. Aktualizace pozastavit na dobu pilotu a zapsat do kalendáře datum, kdy pozastavení vyprší.
5. Víc reproduktorů řešit zesilovačem a pasivními reproduktory z jednoho výstupu, ne Snapcastem.

## Otázky k rozhodnutí

- Smí se Windows na mini PC smazat, nebo má zůstat (pak externí SSD)?
- Jaká je edice Windows (Home nebo Pro)? Rozhoduje o tom, jak moc jdou zkrotit restarty.
- Bude v pilotu jeden reproduktor, nebo dva (předávka a kuchyň)?
