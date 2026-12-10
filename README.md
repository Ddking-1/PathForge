# PathForge

> ## ⚠️ AI-Generated Software Warning
> **Ez a szoftver AI-val készült. Használat előtt olvasd el a korlátokat, és csak megbízható, helyi hálózaton (LAN) futtasd, saját felelősségedre.**
> **This software was built with AI. Read the limitations first and run it only on a trusted local network (LAN), at your own risk.**

Portable, zero-config LAN mesh: discovery, encrypted chat, file transfer, a game launcher **and an admin-free adaptive tunnel (PathFind)** in a single Windows `.exe`.

---

## Letöltés (v1.0.8.2)

| Mit | Hol |
| --- | --- |
| **Teljes csomag (9 játék + exe)** | [v1.0.8.2 Release](https://github.com/Ddking-1/PathForge/releases/tag/v1.0.8.2) - `PathForge_LAN_Pack_v1.0.8.2.zip` (1,22 GB, sha256: `413f5e2f...ad4428`) |
| **Csak az exe** | ugyanott - `PathForge.exe` (11,2 MB) |
| **Tükör (regisztráció nélkül)** | [ghproxy tükör](https://ghproxy.net/https://github.com/Ddking-1/PathForge/releases/download/v1.0.8.2/PathForge_LAN_Pack_v1.0.8.2.zip) |

---

## Magyar

### Mi ez?

A PathForge egyetlen `PathForge.exe`, ami elindulás után megnyit egy helyi webes felületet (`http://127.0.0.1:8787`), és automatikusan megtalálja a hálózaton futó többi PathForge példányt. Nem kell szerver, portforward, regisztráció vagy jelszó – csak egy felhasználónév.

### Új a v1.0.8.2-ben

- **Egységes, játékon belüli szervernév** - minden hosztolt játék ugyanazon a néven jelenik meg a játék saját szerverlistájában / lobbyjában: `PathForge - <Felhasználónév>` (üres névnél `PathForge - Jatekos`). Érintett: Teeworlds, OpenTTD, Armagetron, Warzone 2100, SuperTuxKart, Luanti, OpenRA, Hedgewars, Battle for Wesnoth.
- **Webes kártya** - minden játékkártyán látszik a "Játékon belüli szervernév" sor.
- **Warzone 2100** - a helyi lobby-beállítás elkerüli a `HOST_NOT_ACCESSIBLE` hibát, a LAN hosztolás változatlanul működik.

### Új a v1.0.8-ban

- **Hosztolás admin nélkül** – a webes **Hosztolás** gomb a saját gépeden mindig működik, Windows-admin vagy Game Admin jog nélkül. (Távoli kirúgás / szerepkör-adás továbbra is admin.)
- **PathFind adaptív hálózat** – ha a játék portja foglalt vagy a hálózat blokkolja, a PathForge másik, működő portra hangolja a szervert és a klienst, vagy a saját mux-alagútján viszi át a forgalmat. A kliens mindig `127.0.0.1:<játékport>`-ra csatlakozik, a szerver `0.0.0.0`-n figyel – így nincs Hairpin NAT hiba.
- **Útvonal kijelzés** – a weben és a játék saját termináljában is látszik: `Direkt LAN` / `Adaptív port` / `PathFind Tunnel`.
- **Játékonként külön terminál** – minden indított szerver és kliens saját, látható konzolablakban fut, élő kimenettel; ugyanez a log a weben is olvasható.
- **Előre beállított név, nyelv, szín** – a PathForge-ban megadott név kerül minden játékba (üresen: `Jatekos`), amerikai angol nyelv, és minden játékos-/csapatszín **véletlenszerű**.
- **Beépített OpenTTD alapcsomagok** – OpenGFX / OpenSFX / OpenMSX a `baseset` mappában, 100% offline indulás.
- **Valódi dedikált szerverek** – OpenTTD `-D`, Armagetron `armagetronad_dedicated.exe`, Warzone 2100 `--host`, SuperTuxKart `--server-config --lan-server`.
- **Kisebb csomag** – UPX + veszteséges média-tömörítés + archivum-újracsomagolás (a játéklogika érintetlen).

### Fő funkciók

- **Automatikus felderítés**: IPv6 link-local multicast, mDNS, broadcast, **unicast alhálózat-kopogtatás**, TCP/UDP próbák, STUN, opcionális QUIC/HTTP3 álca, UDP hole punch, valódi NAT-cím tanulás.
- **Jelentés (hol a lyuk)**: a felső sávban a **Jelentés** gomb, valamint `/api/report.json` és `/api/report.md`.
- **Védelem**: Ed25519-tel aláírt hirdetések, ID = kulcs-hash, forrás-IP korlát 512 csomag/mp/IP.
- **Titkosított kapcsolat**: TLS 1.3 + yamux multiplexálás, TOFU kulcs-pin.
- **Telemetria és admin**: admin kulccsal minden kliens névvel, hostnévvel, IP-kkel, OS-verzióval, pinggel és aktuális játékkal; kirúgás, Game Admin jog, szoba-újraindítás.
- **Chat és fájlátvitel**: szobachat, drag & drop fájlküldés; a fogadott fájlok ide kerülnek: `%USERPROFILE%\Downloads\PathForge`.
- **Játéklauncher**: 9 játék, hiányzó játékok automatikus letöltése.
- **Hordozhatóság**: a `games\` mappa tiszta marad; a mentések és konfigok ide mennek: `%USERPROFILE%\Saved Games\PathForge_Saves\<Játék>`.

### Használat

1. Csomagold ki a ZIP-et, és indítsd a `PathForge.exe`-t (nincs telepítés, nincs UAC).
2. Add meg a neved (ez lesz minden játékban a játékosnév).
3. A másik gépen is indítsd el a PathForge-ot – pár másodperc alatt megtalálják egymást.
4. **Játékok** fül → **Hosztolás**. A szerver és a saját kliensed külön terminálablakban indul; a weben látod az útvonalat és az élő szerver-logot.
5. A többieknél a játék megjelenik a listában **Csatlakozás** gombbal.

### PathFind – admin nélküli adaptív tunnel

A PathFind felderíti, mely portokon és útvonalakon lehet átjutni a két gép között, majd a játékot ehhez igazítja:

1. **Dinamikus port-adaptáció** – ha a játék portja foglalt/blokkolt, de a játék portot állít (parancssor vagy config), a szerver és a kliens is arra a portra áll be.
2. **User-space tunnel** – ha a játék portja zárt, de van működő útvonal, a PathForge a saját multiplexált, titkosított csatornáján továbbítja a TCP/UDP forgalmat. A szerver oldalon a tunnel a helyi játékportra csatlakozik, a kliens oldalon egy `127.0.0.1:<játékport>` loopback port nyílik – a játék azt hiszi, helyi szerverhez csatlakozik. Minden port 1024 felett van, **nincs admin/UAC**.
3. **Átláthatóság** – az aktuális út (`Direkt LAN`, `Adaptív port`, `PathFind Tunnel`) a weben és a játék termináljában is látszik.

### Tűzfal (Windows admin nélkül)

A program sosem kér rendszergazdai jogot. Ha a Windows tűzfal tiltja a bejövő forgalmat, automatikusan **tűzfal-barát UDP módba** vált (csak kimenő UDP + hole punch). Ha a weben a sárga tűzfal-figyelmeztetést látod, a LAN/publikus játékosoknak egyszer engedélyezniük kell a hozzáférést – vagy használhatják a PathFind Tunnel-t, ami ezt megkerüli.

- `-listen auto` (alap): a tűzfal-státusz dönt.
- `-listen on` / `-listen off`: kényszerített mód.
- `-fix-firewall`: opcionális, egyszeri UAC-os segéd (nem kötelező).

### Játékok (9)

SuperTuxKart, Teeworlds, Hedgewars, OpenRA, Luanti (Minetest), Battle for Wesnoth, Armagetron Advanced, OpenTTD, Warzone 2100.

**Korlátok:**
- A Xonotic és a Zero-K a v1.0.8-ból kikerült: a Zero-K offline/LAN host nélkül nem értelmezhető, a Xonotic pedig a 2,2 GB-os csomagkeretbe nem fért bele tömörítés után sem.
- A Hedgewars / Wesnoth / OpenRA automatikus csatlakozása best-effort.
- Az automatikus letöltés a játékok hivatalos kiadási oldalait használja; ha egy kiadás neve megváltozik, a letöltés kézi lehet.

### Mappák

| Tartalom | Hely |
| --- | --- |
| Identitás, beállítások, napló | `%LOCALAPPDATA%\PathForge` |
| Játékok (hordozható) | `<PathForge mappa>\games\` |
| Mentések és játék-konfigok | `%USERPROFILE%\Saved Games\PathForge_Saves\` |
| Útvonal-gyorsítótár | `%USERPROFILE%\Saved Games\PathForge_Cache\routes.json` |
| Fogadott fájlok | `%USERPROFILE%\Downloads\PathForge` |

### Fordítás forrásból

```powershell
go mod tidy
go test ./...
go build -trimpath -ldflags="-s -w -H=windowsgui" -o PathForge.exe .\cmd\pathforge
```

---

## English

A single portable Windows executable that discovers other PathForge instances on the LAN, opens a local dark web UI, and provides encrypted chat, file transfer, per-client telemetry, an admin panel and a 9-game launcher. No account, no password – just a username.

- **Hosting without admin (v1.0.8)**: the **Host** button works on your own machine without Windows admin or Game Admin rights. Remote kick/roles still require admin.
- **PathFind adaptive networking (v1.0.8)**: if the game port is taken or blocked, PathForge re-tunes the server and client to a working port, or carries the traffic through its own multiplexed encrypted tunnel. The client always dials `127.0.0.1:<game port>` and the server listens on `0.0.0.0`, which avoids the hairpin-NAT failure.
- **Route visibility**: `Direkt LAN` / `Adaptív port` / `PathFind Tunnel` is shown both in the web UI and in the game's own terminal window.
- **Per-game terminals**: every hosted server and client runs in its own visible console window with live output; the same log is readable in the web UI.
- **Prefilled identity**: the PathForge username (fallback `Jatekos`) is applied to every game, with American English and a **random** player/team colour.
- **Bundled OpenTTD base sets**: OpenGFX / OpenSFX / OpenMSX ship inside `baseset`, so OpenTTD starts fully offline.
- **Real dedicated servers**: OpenTTD `-D`, Armagetron `armagetronad_dedicated.exe`, Warzone 2100 `--host`, SuperTuxKart `--server-config --lan-server`.
- **Discovery**: IPv6 link-local multicast, mDNS, broadcast, unicast subnet probing, TCP/UDP probes, STUN, optional QUIC/HTTP3 masquerade, UDP hole punching, passive recon.
- **Transport**: TLS 1.3 + yamux, Ed25519 identity, TOFU pinning.
- **Admin**: the admin panel is available with a private key (the key is not part of the source or the docs). 4-hour tokens, 6 failed attempts/minute/IP, kick blocks a peer for 5 minutes.
- **No Windows admin needed**: the app runs as a normal user (no UAC prompt) and only writes to your own profile folders.
- **Files**: received files go to `%USERPROFILE%\Downloads\PathForge`.
- **Games**: saves are redirected to `%USERPROFILE%\Saved Games\PathForge_Saves\<Game>`; `games\` stays clean.
- **Limitations**: Xonotic and Zero-K were dropped in v1.0.8 (Zero-K cannot be hosted offline/LAN, Xonotic did not fit the 2.2 GB pack limit after compression). Auto-join for Hedgewars/Wesnoth/OpenRA is best-effort.

**⚠️ AI-Generated Software Warning** – this project was created with AI assistance. Review the code before trusting it on any network, and use it only on a trusted LAN at your own risk.

---

## License

No license is granted. The bundled games are not included; they are downloaded from their official sources and remain under their own licenses.
