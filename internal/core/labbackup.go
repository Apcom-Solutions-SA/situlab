// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

// Sauvegarde CHIFFRÉE des réglages vers lab.apcom (1.24.3, lab ≥ 2.2.0). SECONDE destination (en plus des
// .slbak locaux) : une copie chiffrée de l'environnement complet (réglages, dépôts, connexions, trousseau
// ré-enveloppé) poussée vers lab, listée sur la page profil du membre.
//
// PRINCIPE DE SÉCURITÉ (non négociable) : l'agent ne lit JAMAIS le contenu. Le blob est chiffré CÔTÉ
// SituLab avant l'envoi ; lab stocke du chiffré opaque (jamais la clé, jamais le clair). Le déchiffrement
// se fait EXCLUSIVEMENT dans le cœur, jamais sur un chemin accessible à l'agent. Aucune opération démon /
// CLI / MCP n'expose ces verbes : push/list/restore sont CŒUR ↔ lab, pilotés par la fenêtre.
//
// CLÉ : le blob réutilise le format .slbak (keyring.BuildExport/MakeBundle), scellé sous le SECRET DU JETON
// WebDAV — un secret que l'utilisateur re-détient après un crash (il régénère son jeton depuis son profil
// lab). La clé n'est pas stockée dans lab : elle est RECONSTRUITE par SituLab à partir du jeton. Ce choix
// (jeton seul, sans phrase de passe) est imposé par la cadence automatique 30 min : un push de fond ne peut
// pas réclamer de saisie humaine.

package core

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"situlab/internal/config"
	"situlab/internal/keyring"
)

const labBackupMaxBytes = 10 << 20 // 10 Mio : plafond de blob côté lab (contrat 2.2.0)

// LabBackupPushResult : issue d'un push de sauvegarde des réglages vers lab. Skipped = rien n'avait changé
// depuis la dernière sauvegarde (aucun octet envoyé).
type LabBackupPushResult struct {
	Conn      string `json:"conn"`
	ID        string `json:"id,omitempty"`
	Filename  string `json:"filename,omitempty"`
	Size      int64  `json:"size,omitempty"`
	SHA256    string `json:"sha256,omitempty"`
	CreatedAt string `json:"created_at,omitempty"`
	Kept      int    `json:"kept,omitempty"`
	Purged    int    `json:"purged,omitempty"`
	Keep      int    `json:"keep,omitempty"`
	Skipped   bool   `json:"skipped,omitempty"`
}

// labID : identifiant renvoyé par lab, accepté en NOMBRE ou en CHAÎNE (le contrat 2.2.0 renvoie un id
// numérique) et toujours exposé en chaîne (chemin d'URL, stockage). Robuste au type JSON côté serveur.
type labID string

func (l *labID) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || string(b) == "null" {
		*l = ""
		return nil
	}
	if b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		*l = labID(s)
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(b, &n); err != nil {
		return err
	}
	*l = labID(n.String())
	return nil
}

func (l labID) String() string { return string(l) }

// rawID / rawStr / rawInt : extraction TOLÉRANTE d'un champ depuis un objet JSON décodé, en essayant
// plusieurs noms (le contrat lab peut nommer différemment) et plusieurs types (nombre ou chaîne).
func rawID(m map[string]json.RawMessage, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			var l labID
			if l.UnmarshalJSON(v) == nil && l != "" {
				return l.String()
			}
		}
	}
	return ""
}

func rawStr(m map[string]json.RawMessage, keys ...string) string {
	for _, k := range keys {
		v, ok := m[k]
		if !ok {
			continue
		}
		var s string
		if json.Unmarshal(v, &s) == nil && s != "" {
			return s
		}
		var n json.Number
		if json.Unmarshal(v, &n) == nil {
			return n.String()
		}
	}
	return ""
}

func rawInt(m map[string]json.RawMessage, keys ...string) int64 {
	for _, k := range keys {
		v, ok := m[k]
		if !ok {
			continue
		}
		var n int64
		if json.Unmarshal(v, &n) == nil {
			return n
		}
		var s string
		if json.Unmarshal(v, &s) == nil {
			if iv, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64); err == nil {
				return iv
			}
		}
	}
	return 0
}

// LabBackupItem : une sauvegarde listée (métadonnées seules — aucun contenu). Les tags json servent au
// RENDU vers la fenêtre ; le décodage DEPUIS lab passe par UnmarshalJSON (tolérant au contrat).
type LabBackupItem struct {
	ID        string `json:"id"`
	Filename  string `json:"filename"`
	Size      int64  `json:"size"`
	SHA256    string `json:"sha256,omitempty"`
	CreatedAt string `json:"created_at,omitempty"`
}

func (it *LabBackupItem) UnmarshalJSON(b []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	it.ID = rawID(raw, "id", "ID", "slot")
	it.Filename = rawStr(raw, "name", "filename", "file", "label")
	it.SHA256 = rawStr(raw, "sha256", "hash", "etag", "digest")
	it.CreatedAt = rawStr(raw, "created_at", "created", "createdAt", "date", "time")
	it.Size = rawInt(raw, "size", "bytes", "length")
	return nil
}

// LabBackupIndex : liste des sauvegardes d'un membre (plus récente d'abord), avec la rétention lab.
type LabBackupIndex struct {
	Conn    string          `json:"conn"`
	Count   int             `json:"count"`
	Keep    int             `json:"keep"`
	Backups []LabBackupItem `json:"backups"`
}

// LabBackupRestoreResult : issue d'une récupération (download + déchiffrement cœur + application).
type LabBackupRestoreResult struct {
	Conn       string   `json:"conn"`
	ID         string   `json:"id"`
	Size       int64    `json:"size"`
	SHA256     string   `json:"sha256,omitempty"`
	Categories []string `json:"categories,omitempty"`
}

// sha256Hex renvoie l'empreinte hexadécimale d'un blob (intégrité).
func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// settingsFingerprint : empreinte du CLAIR (config exportable + trousseau brut sur disque) pour sauter un
// push si rien n'a changé. Le chiffré change à chaque fois (sel/nonce aléatoires) : on ne peut pas s'y
// fier ; on hache le clair en amont.
func settingsFingerprint(cfgBytes []byte) string {
	h := sha256.New()
	h.Write(cfgBytes)
	if kr, err := os.ReadFile(keyring.Path()); err == nil {
		h.Write(kr)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// SettingsBackupCfg renvoie le réglage courant de la sauvegarde des réglages vers lab (jamais nil).
func (s *Service) SettingsBackupCfg() config.SettingsBackupCfg {
	cur, err := config.Load()
	if err != nil || cur.SettingsBackup == nil {
		return config.SettingsBackupCfg{}
	}
	return *cur.SettingsBackup
}

// SetSettingsBackup active/désactive la sauvegarde des réglages vers lab et fixe la connexion WebDAV de
// destination. FENÊTRE uniquement. N'envoie rien ; le push se fait par la cadence ou un geste manuel.
func (s *Service) SetSettingsBackup(conn string, enabled bool) error {
	if err := s.assertWritable(); err != nil {
		return err
	}
	s.ioMu.Lock()
	defer s.ioMu.Unlock()
	cur, err := config.Load()
	if err != nil {
		return err
	}
	if cur.SettingsBackup == nil {
		cur.SettingsBackup = &config.SettingsBackupCfg{}
	}
	cur.SettingsBackup.Enabled = enabled
	if strings.TrimSpace(conn) != "" {
		cur.SettingsBackup.Conn = strings.TrimSpace(conn)
	}
	if err := cur.Save(); err != nil {
		return err
	}
	s.publish(cur)
	return nil
}

// LabBackupPush pousse une copie chiffrée de l'environnement complet vers lab. name = libellé d'affichage
// (assaini côté lab). force=false saute si rien n'a changé depuis le dernier push. conn vide = connexion
// configurée (SettingsBackup.Conn). Nécessite une session déverrouillée (DEK pour sceller le trousseau).
func (s *Service) LabBackupPush(conn, name string, force bool) (*LabBackupPushResult, error) {
	dek, err := s.sessionDEK()
	if err != nil {
		return nil, err
	}
	defer zero(dek)
	cur, err := config.Load()
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(conn) == "" && cur.SettingsBackup != nil {
		conn = cur.SettingsBackup.Conn
	}
	sc, base, user, pass, err := s.labdataConnBase(conn)
	if err != nil {
		return nil, err
	}
	cats := normalizeCats(nil) // environnement complet
	subset, keepIDs := buildConfigSubset(cur, cats)
	cfgBytes, err := json.Marshal(subset)
	if err != nil {
		return nil, err
	}
	fp := settingsFingerprint(cfgBytes)
	if !force && cur.SettingsBackup != nil && cur.SettingsBackup.LastHash == fp && cur.SettingsBackup.LastRun != "" {
		return &LabBackupPushResult{Conn: sc.Name, Skipped: true}, nil
	}
	kr, err := keyring.BuildExport(dek, pass, keepIDs)
	if err != nil {
		return nil, err
	}
	inner, err := keyring.MakeBundle(cfgBytes, cats, kr)
	if err != nil {
		return nil, err
	}
	// Le .slbak porte le Config en CLAIR (non secret mais structurel) : on SCELLE l'intégralité dans une
	// enveloppe opaque avant l'envoi — lab ne doit jamais lire le contenu. Clé = secret du jeton WebDAV.
	blob, err := keyring.SealBlob(pass, inner)
	if err != nil {
		return nil, err
	}
	if len(blob) > labBackupMaxBytes {
		return nil, fmt.Errorf("sauvegarde trop volumineuse (%d octets) : plafond 10 Mio côté lab", len(blob))
	}
	if strings.TrimSpace(name) == "" {
		name = "reglages-" + time.Now().Format("20060102-150405")
	}
	q := url.Values{}
	q.Set("name", name)
	status, _, data, err := labfileDo(http.MethodPost, base, user, pass, "/api/espace/backup?"+q.Encode(), blob, map[string]string{"Content-Type": "application/octet-stream"})
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, labfileHTTPError(status, data)
	}
	// Écho de lab décodé TOLÉRAMMENT (mêmes règles que la liste : id nombre-ou-chaîne, noms alternatifs).
	var raw map[string]json.RawMessage
	_ = json.Unmarshal(data, &raw)
	echoID := rawID(raw, "id", "ID", "slot")
	echoFilename := rawStr(raw, "name", "filename", "file", "label")
	echoSHA := rawStr(raw, "sha256", "hash", "etag", "digest")
	echoCreated := rawStr(raw, "created_at", "created", "createdAt", "date", "time")
	echoSize := rawInt(raw, "size", "bytes", "length")
	echoKept := int(rawInt(raw, "kept", "count"))
	echoPurged := int(rawInt(raw, "purged", "pruned"))
	echoKeep := int(rawInt(raw, "keep", "retention", "max"))
	local := sha256Hex(blob)
	if echoSHA != "" && !strings.EqualFold(echoSHA, local) {
		return nil, errors.New("intégrité : l'empreinte renvoyée par lab ne correspond pas au blob envoyé")
	}
	// Traces non sensibles (dernier push) — on recharge pour ne pas écraser Enabled/Conn.
	s.ioMu.Lock()
	if c2, e := config.Load(); e == nil {
		if c2.SettingsBackup == nil {
			c2.SettingsBackup = &config.SettingsBackupCfg{Conn: sc.Name}
		}
		c2.SettingsBackup.LastRun = time.Now().UTC().Format(time.RFC3339)
		c2.SettingsBackup.LastHash = fp
		c2.SettingsBackup.LastID = echoID
		if err := c2.Save(); err == nil {
			s.publish(c2)
		}
	}
	s.ioMu.Unlock()
	return &LabBackupPushResult{
		Conn: sc.Name, ID: echoID, Filename: echoFilename, Size: echoSize, SHA256: local,
		CreatedAt: echoCreated, Kept: echoKept, Purged: echoPurged, Keep: echoKeep,
	}, nil
}

// LabBackupList liste les sauvegardes du membre (métadonnées seules). Lecture seule, cœur ↔ lab.
func (s *Service) LabBackupList(conn string) (*LabBackupIndex, error) {
	cur, err := config.Load()
	if err == nil && strings.TrimSpace(conn) == "" && cur.SettingsBackup != nil {
		conn = cur.SettingsBackup.Conn
	}
	sc, base, user, pass, err := s.labdataConnBase(conn)
	if err != nil {
		return nil, err
	}
	status, _, data, err := labfileDo(http.MethodGet, base, user, pass, "/api/espace/backup", nil, nil)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, labfileHTTPError(status, data)
	}
	idx := &LabBackupIndex{Conn: sc.Name}
	if err := json.Unmarshal(data, idx); err != nil {
		return nil, fmt.Errorf("liste des sauvegardes illisible : %w", err)
	}
	idx.Conn = sc.Name
	idx.Count = len(idx.Backups)
	return idx, nil
}

// labBackupAltID résout l'identifiant « de l'autre forme » d'une sauvegarde (id numérique ↔ nom) via la
// liste, pour tolérer les deux conventions de clé possibles du contrat lab. Chaîne vide si rien ne colle.
func (s *Service) labBackupAltID(base, user, pass, id string) string {
	status, _, data, err := labfileDo(http.MethodGet, base, user, pass, "/api/espace/backup", nil, nil)
	if err != nil || status < 200 || status >= 300 {
		return ""
	}
	var idx LabBackupIndex
	if json.Unmarshal(data, &idx) != nil {
		return ""
	}
	for _, it := range idx.Backups {
		if it.ID == id && it.Filename != "" {
			return it.Filename
		}
		if it.Filename == id && it.ID != "" {
			return it.ID
		}
	}
	return ""
}

// LabBackupRestore télécharge UNE sauvegarde chiffrée, VÉRIFIE son intégrité (sha256/ETag) puis la
// DÉCHIFFRE dans le cœur et l'applique (ImportConfig). La clé est dérivée du jeton WebDAV ; le clair ne
// transite jamais par un chemin agent. Sur un poste configuré : session déverrouillée requise (fusion sous
// la DEK locale, le PIN local ne change pas).
func (s *Service) LabBackupRestore(conn, id string) (*LabBackupRestoreResult, error) {
	if strings.TrimSpace(id) == "" {
		return nil, errors.New("identifiant de sauvegarde requis")
	}
	cur, err := config.Load()
	if err == nil && strings.TrimSpace(conn) == "" && cur.SettingsBackup != nil {
		conn = cur.SettingsBackup.Conn
	}
	sc, base, user, pass, err := s.labdataConnBase(conn)
	if err != nil {
		return nil, err
	}
	status, hdr, data, err := labfileDo(http.MethodGet, base, user, pass, "/api/espace/backup/"+url.PathEscape(id), nil, nil)
	if err != nil {
		return nil, err
	}
	if status == http.StatusNotFound {
		// Le contrat lab peut indexer une sauvegarde par id numérique OU par nom : si l'identifiant fourni
		// ne résout pas, on cherche son équivalent dans la liste et on réessaie une fois.
		if alt := s.labBackupAltID(base, user, pass, id); alt != "" && alt != id {
			status, hdr, data, err = labfileDo(http.MethodGet, base, user, pass, "/api/espace/backup/"+url.PathEscape(alt), nil, nil)
			if err != nil {
				return nil, err
			}
			id = alt
		}
	}
	if status < 200 || status >= 300 {
		return nil, labfileHTTPError(status, data)
	}
	local := sha256Hex(data)
	if etag := strings.Trim(hdr.Get("ETag"), `"`); etag != "" && !strings.EqualFold(etag, local) {
		return nil, errors.New("intégrité : le blob téléchargé ne correspond pas à son empreinte — restauration refusée")
	}
	// Ouvre l'enveloppe opaque (clé = secret du jeton WebDAV) → récupère le .slbak, puis applique.
	inner, err := keyring.OpenBlob(pass, data)
	if err != nil {
		return nil, fmt.Errorf("déchiffrement de la sauvegarde impossible (jeton WebDAV incorrect ?) : %w", err)
	}
	b, err := keyring.ParseBundle(inner)
	if err != nil {
		return nil, err
	}
	if err := s.ImportConfig(pass, inner); err != nil {
		return nil, err
	}
	return &LabBackupRestoreResult{Conn: sc.Name, ID: id, Size: int64(len(data)), SHA256: local, Categories: normalizeCats(b.Categories)}, nil
}
