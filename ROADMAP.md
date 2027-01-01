# ROADMAP — Kitchen

Lokální koordinace kuchyně a placu: hlasová hlášení objednávek, fronta s claimem, ETA na displejích; Go server + SQLite na LAN, bez cloudu.

Rozdíl mezi plánem a skutečným stavem k **1. 1. 2027**, ověřeno proti hlavní větvi repa. Co z repa ověřit nejde, je označené „neověřeno“.

## Stav

- Stav: aktivní (pilot)
- Poslední commit 2027-01-01
- Sdílené balíčky: žádné; chybí Ol1n Pass, telemetrie, žádost o hodnocení

## Zbývá

- [ ] Pilot v reálném podniku: přejímka na cílovém boxu (N100 Linux nebo Windows 11) — checklist 5 nezaškrtnutých kroků v `docs/install-linux.md` (mDNS, `-check -speak`, zkušební bon, restart, výpadek proudu); `docs/target-machine-test.md`.
- [ ] Windows 11: první instalace na skutečném stroji (Windows 11 Pro) prošla 1. 1. 2027 — 11 kroků, služba běží, server odpovídá. Hlasu nebylo rozumět (česká písmena se rozpadala v kódové stránce Windows); oprava je ve vydání `windows-test-2` a na Windows ještě ověřená není. Zbývá zkouška podle `docs/windows-test.md`: srozumitelný hlas, aktualizace přes starou instalaci, druhé spuštění beze změn, zvuk ze služby po restartu bez přihlášení. Linux box: neověřeno.
- [ ] Fáze 0 plánu: pozorování pilotu (`docs/pilot-observation.md` je jen šablona) a rozhodnutí o ingestu (API pokladny / ESC/POS proxy / tablet), umístění reproduktoru a displeje, bump bar vs. dotyk (`docs/PLAN.md` §5, §7).
- [ ] Fáze 2 integrace POS (Dotykačka, Storyous/Teya, Septim): v repu je jen ESC/POS ingest (`internal/ingest`) (`docs/PLAN.md` §5).
- [ ] Fáze 3 hlas dovnitř (wake word + whisper.cpp na LAN boxu) a Fáze 4 učení prep-time/analytika (`docs/PLAN.md`; neověřeno, zda něco z toho existuje — v `internal/` jsou queue, eta, tts, ingest, hub, api, store).
- [ ] Fáze 5 produkt: instalační image pro N100, onboarding do 1 hodiny, segment gastro na olin.now/business (`docs/PLAN.md`).
- [ ] iOS beta (`docs/beta-ios.md`) — stav neověřen.

## Údržba

Po milníku odškrtni hotové, doplň nové a oprav datum. Podrobnosti patří do plánů, tady je jen výtah.
