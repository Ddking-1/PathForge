package app

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"time"

	"pathforge/internal/proto"
)

const (
	// AdminTokenTTL az admin munkamenet élettartama.
	AdminTokenTTL = 4 * time.Hour
	// adminRateLimit a percenkénti próbálkozások száma IP-nként.
	adminRateLimit = 6
)

// AdminGrant kulcs nélkül ad admin tokent a helyi, megbízható webes felületnek.
// A szerver csak 127.0.0.1-re figyel, ezért a helyi felület nem igényel kulcsot,
// és ehhez semmilyen rendszerszintű (UAC / adminisztrátori) jog nem kell.
func (a *App) AdminGrant(ip string) (string, time.Time, error) {
	if ip == "" {
		ip = "local"
	}
	return a.issueAdminToken(time.Now(), ip)
}

// issueAdminToken létrehoz és regisztrál egy admin tokent.
func (a *App) issueAdminToken(now time.Time, ip string) (string, time.Time, error) {
	var raw [24]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", time.Time{}, err
	}
	token := hex.EncodeToString(raw[:])
	exp := now.Add(AdminTokenTTL)
	a.mu.Lock()
	for t, e := range a.adminTokens {
		if now.After(e) {
			delete(a.adminTokens, t)
		}
	}
	a.adminTokens[token] = exp
	a.mu.Unlock()
	a.logf("admin belépés (%s)", ip)
	a.Publish("state", "admin", nil)
	return token, exp, nil
}

// AdminLogin ellenőrzi a privát admin kulcsot és admin tokent ad.
func (a *App) AdminLogin(key, ip string) (string, time.Time, error) {
	if ip == "" {
		ip = "local"
	}
	now := time.Now()
	a.mu.Lock()
	hist := a.attempts[ip]
	cut := now.Add(-time.Minute).Unix()
	kept := hist[:0]
	for _, ts := range hist {
		if ts >= cut {
			kept = append(kept, ts)
		}
	}
	if len(kept) >= adminRateLimit {
		a.attempts[ip] = kept
		a.mu.Unlock()
		return "", time.Time{}, errors.New("túl sok próbálkozás, várj egy percet")
	}
	a.attempts[ip] = append(kept, now.Unix())
	a.mu.Unlock()

	if !a.AdminKeyOK(key) {
		a.logf("sikertelen admin belépési kísérlet (%s)", ip)
		return "", time.Time{}, errors.New("érvénytelen admin kulcs")
	}
	return a.issueAdminToken(now, ip)
}

// AdminLogout érvényteleníti az admin tokent.
func (a *App) AdminLogout(token string) {
	a.mu.Lock()
	delete(a.adminTokens, token)
	a.mu.Unlock()
	a.Publish("state", "admin", nil)
}

// Kick kirúgja a peert és 5 percre kitiltja a szobából.
func (a *App) Kick(peerID, reason string) error {
	if peerID == "" {
		return errors.New("hiányzó peer azonosító")
	}
	if peerID == a.Ident.ID {
		return errors.New("a saját példány nem rúgható ki")
	}
	if reason == "" {
		reason = "az admin kirúgta"
	}
	a.mu.Lock()
	a.Cfg.Blocked[peerID] = time.Now().Add(5 * time.Minute).Unix()
	sess := a.sessions[peerID]
	name := a.PeerNameLocked(peerID)
	a.mu.Unlock()
	a.saveConfig()
	if sess != nil {
		_ = sess.send(proto.Envelope{Type: "kick", Kick: &proto.Kick{Reason: reason}})
	}
	a.logf("peer kirúgva: %s (%s)", name, reason)
	a.Publish("state", "kick", peerID)
	if sess != nil {
		go func() {
			time.Sleep(150 * time.Millisecond)
			sess.Close("admin kirúgta")
		}()
	}
	return nil
}

// Unblock feloldja egy peer ideiglenes kitiltását.
func (a *App) Unblock(peerID string) error {
	if peerID == "" {
		return errors.New("hiányzó peer azonosító")
	}
	a.mu.Lock()
	delete(a.Cfg.Blocked, peerID)
	a.mu.Unlock()
	a.saveConfig()
	a.logf("kitiltás feloldva: %s", peerID)
	a.Publish("state", "unblock", peerID)
	return nil
}

// RestartRoom újraindítja a felderítést és bontja a kapcsolatokat.
func (a *App) RestartRoom() error {
	return a.restartRoom()
}

// SetSelfGameAdmin beállítja a helyi Game Admin jogot.
func (a *App) SetSelfGameAdmin(v bool) {
	a.setSelfGameAdmin(v)
}

// BlockedList a még érvényes kitiltásokat adja vissza.
func (a *App) BlockedList() []BlockedView {
	now := time.Now().Unix()
	a.mu.RLock()
	defer a.mu.RUnlock()
	out := make([]BlockedView, 0, len(a.Cfg.Blocked))
	for id, until := range a.Cfg.Blocked {
		if until <= now {
			continue
		}
		out = append(out, BlockedView{ID: id, Name: a.PeerNameLocked(id), Until: until, Seconds: until - now})
	}
	return out
}

// AdminRemaining a token hátralévő élettartama másodpercben.
func (a *App) AdminRemaining(token string) int64 {
	a.mu.RLock()
	defer a.mu.RUnlock()
	exp, ok := a.adminTokens[token]
	if !ok {
		return 0
	}
	left := int64(time.Until(exp).Seconds())
	if left < 0 {
		return 0
	}
	return left
}
