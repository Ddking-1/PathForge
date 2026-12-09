# PathForge

> ## ⚠️ AI-Generated Software Warning
> **Ez a szoftver AI-val készült. Használat előtt olvasd el a korlátokat, és csak megbízható, helyi hálózaton (LAN) futtasd, saját felelősségedre.**
> **This software was built with AI. Read the limitations first and run it only on a trusted local network (LAN), at your own risk.**

Portable, zero-config LAN mesh: discovery, encrypted chat, file transfer and an 11-game launcher in a single Windows `.exe`.

---

## Letöltés

- **Teljes csomag (v1.0.7, 1.0.6 motor)**: <https://github.com/Ddking-1/PathForge/releases/tag/v1.0.7> - `PathForge_LAN_Pack.zip` (9 játék + exe)
- **Csak az exe (v1.0.6)**: <https://github.com/Ddking-1/PathForge/releases/tag/v1.0.6> - `PathForge.exe`
- **Tükör (regisztráció nélkül)**: https://send.vis.ee/download/2d5af4867e648bc4/#rnAWhU6y5WvHCpvsRDhbTQ - 3 napig vagy 20 letöltésig, a ZIP MD5-e: `7CB7D4FB57EF253EE8EDEDD3224EE7A6`

---

## Magyar

### Mi ez?

A PathForge egyetlen `PathForge.exe`, ami elindulás után megnyit egy helyi webes felületet (`http://127.0.0.1:8787`), és automatikusan megtalálja a hálózaton futó többi PathForge példányt. Nem kell szerver, portforward, regisztráció vagy jelszó – csak egy felhasználónév.

### Fő funkciók

- **Automatikus felderítés**: IPv6 link-local multicast, mDNS, broadcast, **unicast alhálózat-kopogtatás** (a routeren is átmegy), TCP/UDP próbák, STUN, opcionális QUIC/HTTP3 álca, UDP hole punch, **valódi NAT-cím tanulás** (a peer lyukasztó csomagjából), passzív nyomok (DNS cache, netstat, LLMNR, SSDP, NBNS).
- **Jelentés (hol a lyuk)**: a felület tetején a **Jelentés** gomb, valamint `/api/report.json` és `/api/report.md`. Megmutatja az aktív csatornákat, a peer-enkénti kapcsolatot, a sikertelen cím/port próbákat, a helyi alhálózatokat és a védelmi számlálókat.
- **Gyors felderítés**: induláskor azonnal, majd 1,5 / 4 / 8 mp múlva, utána 20 mp-enként; célzott /24 (max. 508 cím) plusz a megismert peer-ek /24-e, duplikátum-szűréssel. Új címnél azonnali kör.
- **Védelem**: Ed25519-tel aláírt hirdetések, ID = kulcs-hash (hamis név kizárva), forrás-IP korlát 512 csomag/mp/IP; az elutasított és korlátozott csomagok száma a jelentésben látszik.
- **Titkosított kapcsolat**: TLS 1.3 + yamux multiplexálás, Ed25519 identitás, TOFU kulcs-pin.
- **Telemetria és admin**: admin kulccsal (lásd lent) látható minden kliens névvel, hostnévvel, IP-kkel, publikus IP-vel, OS-verzióval, kapcsolattípussal, pinggel és aktuális játékkal. Kirúgás (5 perces kitiltás), Game Admin jog adása/elvétele, szoba újraindítása.
- **Chat és fájlátvitel**: szobachat, drag & drop fájlküldés; a fogadott fájlok ide kerülnek: `%USERPROFILE%\Downloads\PathForge`.
- **Játéklauncher**: 11 játék, hiányzó játékok automatikus letöltése (GitHub release / hivatalos URL), haladásjelzéssel.
- **Smart memory**: a sikeres útvonalak a `%USERPROFILE%\Saved Games\PathForge_Cache\routes.json` fájlba mentődnek, és induláskor nem blokkoló módon újrapróbálódnak.
- **Hordozhatóság**: a `games\` mappa tiszta marad; a mentések és konfigok ide mennek: `%USERPROFILE%\Saved Games\PathForge_Saves\<Játék>`. A tutorialok és a profilregisztráció előre be vannak állítva.

### Használat

1. Csomagold ki a `PathForge_LAN_Pack.zip` fájlt, és indítsd a `PathForge_Portable\PathForge.exe`-t.
2. Add meg a felhasználónevedet – ez minden játéknak automatikusan átadódik.
3. A böngésző megnyílik. A „Tipp megadása (IP / Hostname / Port)” mezővel azonnal célzottan kereshetsz egy gépet.
4. Játékok fül: ha egy játék hiányzik, kattints az **Automata letöltés** gombra, vagy futtasd a `games\download_all_games.ps1` szkriptet.
5. Hosztolás: a saját gépeden a **Hosztolás** gomb azonnal működik (helyi admin), így a többieknél megjelenik az egykattintásos **Csatlakozás**. A **Saját játék** gomb szoba nélkül, helyben indít.

### Admin

- Az admin felület privát kulccsal érhető el (a kulcs nem része a forrásnak vagy a dokumentációnak).
- A program futtatásához **nem kell Windows adminisztrátori jog (UAC)**: normál felhasználóként indul, és csak a saját profil mappáiba ír (`%LOCALAPPDATA%`, `%USERPROFILE%\Saved Games`, `%USERPROFILE%\Downloads`).
- A token 4 óráig érvényes; IP-nként percenként 6 hibás próbálkozás engedett.

### Hálózati mód és tűzfal (Windows admin nélkül)

A program induláskor kiolvassa a Windows tűzfal szabályait (registry, admin jog nélkül). Ha a bejövő forgalom engedélyezett az exe-hez, **teljes módban** indul (TCP + QUIC). Ha nincs engedély (vagy tiltó szabály van), automatikusan **tűzfal-barát UDP módba** vált: csak UDP/QUIC socketet nyit, TCP figyelőt nem, így a Windows **nem kér engedélyt**. A kapcsolat a két fél kimenő UDP csomagjaival (lyukasztással) jön létre, admin nélkül is. A felület tetején megjelenő sávon a **Teljes hálózati mód (TCP) bekapcsolása** gombbal lehet utólag TCP figyelőt nyitni.

Ha a két gép nem egy alhálózaton van (a broadcast nem megy át a routeren), a program **unicast kopogtatással** végigkérdezi a helyi /24-es tartományt, és a peer hirdetése mellé küldött **lyukasztó csomagból megtanulja a másik fél valódi, külső IP:port párját**, majd arra küldi a QUIC lyukasztást. Így a NAT mögötti, „elzártabb" gép is elérhető, továbbra is admin és UAC nélkül.

Amit ez **nem** tud: hamis forrás-címet (spoofing) beállítani – ahhoz nyers socket és admin jog kellene. A sikeres áttörés mindig kölcsönös, kimenő forgalmon alapul, ezért nem is kell hozzá emelés.

- `-listen auto` (alap): a tűzfal-státusz dönt (engedélyezett → teljes, tiltott/ismeretlen → UDP).
- `-listen on`: mindenképp teljes mód (TCP + QUIC).
- `-listen off`: soha nem nyit portot.
- `-fix-firewall`: opcionális, egyszeri UAC-os segéd, ami allow szabályt ad az exe-hez. Nem kötelező, a program enélkül is működik.

### Játékok

SuperTuxKart, Teeworlds, Xonotic, Hedgewars, OpenRA, Luanti (Minetest), Zero-K, Battle for Wesnoth, Armagetron Advanced, OpenTTD, Warzone 2100.

**Korlátok:**
- A Zero-K saját fiókot igényel a lobbyhoz; a PathForge ezt nem tudja kiváltani.
- A Hedgewars / Armagetron / Wesnoth / OpenRA automatikus csatlakozása best-effort, élesben nem tesztelt.
- A játékok automatikus letöltése a játékok hivatalos kiadási oldalait használja; ha egy kiadás neve megváltozik, a letöltés kézi lehet.

### Mappák

| Tartalom | Hely |
| --- | --- |
| Identitás, beállítások, napló | `%LOCALAPPDATA%\PathForge` |
| Játékok (hordozható) | `PathForge_Portable\games\` |
| Mentések | `%USERPROFILE%\Saved Games\PathForge_Saves\` |
| Útvonal-gyorsítótár | `%USERPROFILE%\Saved Games\PathForge_Cache\routes.json` |
| Fogadott fájlok | `%USERPROFILE%\Downloads\PathForge` |

### Fordítás forrásból

```powershell
go mod tidy
go test ./...
go build -trimpath -ldflags="-s -w -H=windowsgui" -o PathForge_Portable\PathForge.exe .\cmd\pathforge
```

Követelmény: Go 1.26+ (Windows). A kétpéldányos integrációs teszt: `test\integration.ps1`.

---

## English

A single portable Windows executable that discovers other PathForge instances on the LAN, opens a local dark web UI, and provides encrypted chat, file transfer, per-client telemetry, an admin panel and an 11-game launcher. No account, no password – just a username.

- **Discovery**: IPv6 link-local multicast, mDNS, broadcast, TCP/UDP probes, STUN, optional QUIC/HTTP3 masquerade, 256-port UDP hole punching, passive recon.
- **Transport**: TLS 1.3 + yamux, Ed25519 identity, TOFU pinning.
- **Admin**: the admin panel is available with a private key (the key is not part of the source or the docs). 4-hour tokens, 6 failed attempts/minute/IP, kick blocks a peer for 5 minutes.
- **No Windows admin needed**: the app runs as a normal user (no UAC prompt) and only writes to your own profile folders (`%LOCALAPPDATA%`, `%USERPROFILE%\Saved Games`, `%USERPROFILE%\Downloads`).
- **Firewall-aware**: it reads the Windows firewall rules (no admin rights) and only opens a listening port when inbound traffic is already allowed for this exe. Otherwise it starts in **passive mode** (no port, no UAC prompt); the banner button "Hálózati mód bekapcsolása" opens the port later. `-listen auto|on|off` overrides this; rejecting a UAC prompt never stops the app.
- **Files**: received files go to `%USERPROFILE%\Downloads\PathForge`.
- **Games**: saves are redirected to `%USERPROFILE%\Saved Games\PathForge_Saves\<Game>`; `games\` stays clean.
- **Limitations**: Zero-K requires its own account; auto-join for Hedgewars/Armagetron/Wesnoth/OpenRA is best-effort and untested.

**⚠️ AI-Generated Software Warning** – this project was created with AI assistance. Review the code before trusting it on any network, and use it only on a trusted LAN at your own risk.

---

## License

No license is granted. The bundled games are not included; they are downloaded from their official sources and remain under their own licenses.
