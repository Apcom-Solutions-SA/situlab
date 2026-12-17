// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package core

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"situlab/internal/config"
	"situlab/internal/gitx"
	"situlab/internal/keyring"
	"situlab/internal/sftp"
	"situlab/internal/webdav"
)

// depotFS : surface commune d'une cible de dépôt (SFTP ou WebDAV). *sftp.Client la
// satisfait déjà ; webdavDepot l'adapte au client WebDAV. Permet un moteur de dépôt
// unique quel que soit le protocole (le WebDAV/443 passe les VPN comme ProtonVPN).
type depotFS interface {
	List(dir string) ([]sftp.Entry, error)
	Stat(p string) (sftp.Entry, bool, error)
	MkdirAll(dir string) error
	Put(remote string, content []byte, mod time.Time) error
	Close() error
}

// webdavDepot adapte *webdav.Client à depotFS. Les chemins sont relatifs à l'URL de base
// (déjà jaillée côté serveur par l'accès de dépôt). Modèle REST : pas de modtime à l'envoi.
type webdavDepot struct{ cl *webdav.Client }

func wdCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 5*time.Minute)
}

func (w *webdavDepot) List(dir string) ([]sftp.Entry, error) {
	ctx, cancel := wdCtx()
	defer cancel()
	es, err := w.cl.List(ctx, dir)
	if err != nil {
		return nil, err
	}
	out := make([]sftp.Entry, 0, len(es))
	for _, e := range es {
		out = append(out, sftp.Entry{Name: e.Name, Path: e.Path, IsDir: e.IsDir, Size: e.Size, ModTime: parseWebDAVTime(e.Modified)})
	}
	return out, nil
}

func (w *webdavDepot) Stat(p string) (sftp.Entry, bool, error) {
	parent := path.Dir(p)
	base := path.Base(p)
	ctx, cancel := wdCtx()
	defer cancel()
	es, err := w.cl.List(ctx, parent)
	if err != nil {
		// dossier parent absent => la cible n'existe pas (pas une erreur de dépôt)
		return sftp.Entry{}, false, nil
	}
	for _, e := range es {
		if e.Name == base {
			return sftp.Entry{Name: e.Name, Path: e.Path, IsDir: e.IsDir, Size: e.Size, ModTime: parseWebDAVTime(e.Modified)}, true, nil
		}
	}
	return sftp.Entry{}, false, nil
}

func (w *webdavDepot) MkdirAll(dir string) error {
	dir = config.SFTPCleanPath(dir)
	if dir == "/" || dir == "" {
		return nil
	}
	segs := strings.Split(strings.Trim(dir, "/"), "/")
	cur := ""
	for _, s := range segs {
		cur += "/" + s
		ctx, cancel := wdCtx()
		// Mkcol renvoie nil si la collection existe déjà (405) ; on tolère les autres aléas
		// intermédiaires (un vrai problème ressortira au Put du fichier).
		_ = w.cl.Mkcol(ctx, cur)
		cancel()
	}
	return nil
}

func (w *webdavDepot) Put(remote string, content []byte, _ time.Time) error {
	ctx, cancel := wdCtx()
	defer cancel()
	return w.cl.Put(ctx, remote, content)
}

func (w *webdavDepot) Close() error { return nil }

func parseWebDAVTime(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	for _, layout := range []string{time.RFC1123, time.RFC1123Z, time.RFC3339} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

// ErrNoSFTP : aucune connexion SFTP ne correspond.
var ErrNoSFTP = errors.New("dépôt SFTP introuvable")

// Stratégies de collision au dépôt (que faire si le fichier distant existe déjà).
const (
	SFTPOnExistNewer     = "newer"     // déposer si la source est plus récente que le distant (défaut)
	SFTPOnExistOverwrite = "overwrite" // écraser systématiquement
	SFTPOnExistSkip      = "skip"      // ne jamais écraser l'existant
)

// sftpKeyID : identifiant du secret SFTP au trousseau, espace de noms distinct des instances git et
// des clouds pour éviter toute collision.
func sftpKeyID(name string) string { return "sftp/" + name }

// SFTPSource décrit CE QU'ON DÉPOSE : des fichiers physiques, ou l'arbre d'un dépôt git.
type SFTPSource struct {
	Kind string `json:"kind"` // "files" (dossier local) | "git" (dépôt local ou URL publique)
	Path string `json:"path"` // files : dossier local ; git : chemin d'un dépôt local OU URL publique
	Ref  string `json:"ref"`  // git : branche/tag/commit (défaut HEAD) — fichiers SUIVIS de ce ref
}

// SFTPProgress : état d'avancement d'un DÉPÔT (publication WebDAV/SFTP, « depuis git » compris), poussé
// vers l'UI pour un suivi VISUEL — l'utilisateur voit ce qui se passe, ce qui réussit, ce qui échoue et
// pourquoi (comme l'arrêt et les sauvegardes). Un seul relais, câblé par l'App sur « sftp:progress ».
type SFTPProgress struct {
	Active    bool   `json:"active"`
	Conn      string `json:"conn"`
	RemoteDir string `json:"remote_dir"`
	// Phase : clone | export | connect | scan | upload | done.
	Phase  string `json:"phase"`
	Detail string `json:"detail"` // libellé humain de l'étape (ex. « clonage du dépôt git… »)
	// Progression fichier par fichier (phases scan/upload).
	Index int    `json:"index"` // fichier courant (1-based)
	Total int    `json:"total"` // total de fichiers
	File  string `json:"file"`  // chemin relatif du fichier courant
	// Bilan courant/finale.
	Created     int    `json:"created"`
	Overwritten int    `json:"overwritten"`
	Skipped     int    `json:"skipped"`
	OK          bool   `json:"ok"`  // (phase "done") succès global
	Err         string `json:"err"` // (phase "done") raison de l'échec, le cas échéant
	DryRun      bool   `json:"dry_run"`
}

// SetSFTPProgress enregistre le relais d'avancement des dépôts (posé au démarrage par l'App).
func (s *Service) SetSFTPProgress(fn func(SFTPProgress)) { s.sftpProg = fn }

func (s *Service) emitSFTP(ev SFTPProgress) {
	if s.sftpProg != nil {
		s.sftpProg(ev)
	}
}

// SFTPFileOp décrit le sort d'UN fichier dans un dépôt (plan ou exécution).
type SFTPFileOp struct {
	Rel       string    `json:"rel"`                  // chemin relatif (lisible)
	Remote    string    `json:"remote"`               // chemin distant final
	Action    string    `json:"action"`               // "create" | "overwrite" | "skip"
	Size      int64     `json:"size"`                 // taille source (octets)
	LocalMod  time.Time `json:"local_mod"`            // date de la source
	RemoteMod time.Time `json:"remote_mod,omitempty"` // date du distant (zéro si inexistant)
}

// SFTPDepositReport : bilan d'un dépôt — ce que l'humain valide dans la fenêtre (créés/écrasés/ignorés
// avec les dates), ou ce qu'un plan (dry-run) annonce avant d'agir.
type SFTPDepositReport struct {
	Conn        string       `json:"conn"`
	RemoteDir   string       `json:"remote_dir"`
	Source      string       `json:"source"`
	DryRun      bool         `json:"dry_run"`
	Total       int          `json:"total"`
	Created     int          `json:"created"`
	Overwritten int          `json:"overwritten"`
	Skipped     int          `json:"skipped"`
	Ops         []SFTPFileOp `json:"ops"`
}

// SFTPConns renvoie une copie des connexions SFTP configurées (relecture disque).
func (s *Service) SFTPConns() []config.SFTPConn {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lockedReload()
	return append([]config.SFTPConn(nil), s.cfg.SFTPConns...)
}

// AddSFTP connecte un serveur SFTP. Teste la connexion AVANT de persister et MÉMORISE l'empreinte de la
// clé d'hôte présentée (trust on first use). auth = "password" (secret = mot de passe) ou "key" (secret
// = clé privée PEM, passphrase = sa phrase, vide si aucune). Transactionnel : si la sauvegarde échoue,
// le secret est retiré du trousseau. FENÊTRE uniquement (réglage de connexion).
func (s *Service) AddSFTP(name, host string, port int, user, auth, rootDir, secret, passphrase string) error {
	if err := s.assertWritable(); err != nil {
		return err
	}
	name = strings.TrimSpace(name)
	host = strings.TrimSpace(host)
	user = strings.TrimSpace(user)
	auth = strings.TrimSpace(strings.ToLower(auth))
	if auth == "" {
		auth = config.SFTPAuthPassword
	}
	if name == "" || host == "" || user == "" {
		return errors.New("nom, hôte et identifiant sont requis")
	}
	if auth != config.SFTPAuthPassword && auth != config.SFTPAuthKey {
		return fmt.Errorf("méthode d'authentification inconnue : %q (password | key)", auth)
	}
	if secret == "" {
		return errors.New("secret requis (mot de passe, ou clé privée SSH selon la méthode)")
	}
	if port <= 0 {
		port = config.SFTPDefaultPort
	}

	// Test de connexion AVANT toute persistance. WebDAV (URL http[s]) : test HTTPS, pas d'empreinte
	// d'hôte. SFTP : dial + capture de l'empreinte (TOFU).
	webDAV := strings.HasPrefix(strings.ToLower(host), "http://") || strings.HasPrefix(strings.ToLower(host), "https://")
	var hostKey, connProto string
	if webDAV {
		// App-password WebDAV : jamais d'espace signifiante aux extrémités. Un collage avec une
		// espace ou un retour-ligne final partait verbatim et faisait échouer l'auth (401 « refusé »,
		// alors que l'identifiant/mot de passe étaient bons). On aligne sur le backup cloud (cloud.go).
		secret = strings.TrimSpace(secret)
		auth = config.SFTPAuthPassword
		connProto = "webdav"
		ctx, cancel := wdCtx()
		err := webdav.New(host, user, secret, "situlab").TestConnection(ctx)
		cancel()
		if err != nil {
			return fmt.Errorf("échec de connexion WebDAV à %s (%s) : %w", host, user, err)
		}
	} else {
		cl, hk, err := sftp.Dial(host, port, user, auth, secret, passphrase, "")
		if err != nil {
			return fmt.Errorf("échec de connexion SFTP à %s@%s:%d : %w", user, host, port, err)
		}
		_ = cl.Close()
		hostKey = hk
	}

	dek, err := s.sessionDEK()
	if err != nil {
		return err
	}
	defer zero(dek)

	s.ioMu.Lock()
	defer s.ioMu.Unlock()
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if cfg.FindSFTP(name) != nil {
		return fmt.Errorf("un dépôt SFTP « %s » existe déjà", name)
	}
	kr, err := keyring.Load()
	if err != nil {
		return err
	}
	if err := kr.SetToken(dek, sftpKeyID(name), host, nil, secret); err != nil {
		return fmt.Errorf("écriture du secret dans le trousseau impossible : %w", err)
	}
	if auth == config.SFTPAuthKey && passphrase != "" {
		if err := kr.SetPassword(dek, sftpKeyID(name), passphrase); err != nil {
			_ = kr.DeleteToken(sftpKeyID(name))
			return fmt.Errorf("écriture de la phrase de clé impossible : %w", err)
		}
	}
	sc := config.SFTPConn{
		Name: name, Host: host, Port: port, User: user, Auth: auth,
		RootDir: config.SFTPCleanPath(rootDir), HostKey: hostKey, Proto: connProto, Default: len(cfg.SFTPConns) == 0,
	}
	cfg.SFTPConns = append(cfg.SFTPConns, sc)
	s.resignPolicy(cfg) // la policy inclut cette connexion (hôte + empreinte signés, fermeture P3)
	if err := cfg.Save(); err != nil {
		_ = kr.DeleteToken(sftpKeyID(name)) // rollback trousseau
		return err
	}
	s.publish(cfg)
	return nil
}

// RemoveSFTP supprime une connexion SFTP (et son secret du trousseau).
func (s *Service) RemoveSFTP(name string) error {
	if err := s.assertWritable(); err != nil {
		return err
	}
	s.ioMu.Lock()
	defer s.ioMu.Unlock()
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	real, ok := cfg.RemoveSFTP(name)
	if !ok {
		return ErrNoSFTP
	}
	s.resignPolicy(cfg)
	if err := cfg.Save(); err != nil {
		return err
	}
	if kr, err := keyring.Load(); err == nil {
		_ = kr.DeleteToken(sftpKeyID(real))
	}
	s.publish(cfg)
	return nil
}

// SetDefaultSFTP marque une connexion SFTP comme défaut.
func (s *Service) SetDefaultSFTP(name string) error {
	if err := s.assertWritable(); err != nil {
		return err
	}
	s.ioMu.Lock()
	defer s.ioMu.Unlock()
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if !cfg.SetDefaultSFTP(name) {
		return ErrNoSFTP
	}
	if err := cfg.Save(); err != nil {
		return err
	}
	s.publish(cfg)
	return nil
}

// EditSFTP modifie une connexion SFTP EXISTANTE (hôte, port, identifiant, dossier racine, méthode) et,
// optionnellement, le secret (mot de passe ou clé privée ; vide = on garde l'actuel) et la phrase de la
// clé. Nom stable (identifiant du trousseau). Re-teste la connexion AVANT de persister et RE-MÉMORISE
// l'empreinte de la clé d'hôte présentée (l'humain édite en fenêtre : TOFU re-scellé, le serveur ou sa
// clé ont pu légitimement changer). Transactionnel best-effort. FENÊTRE uniquement.
func (s *Service) EditSFTP(name, host string, port int, user, auth, rootDir, newSecret, newPassphrase string) error {
	if err := s.assertWritable(); err != nil {
		return err
	}
	name = strings.TrimSpace(name)
	host = strings.TrimSpace(host)
	user = strings.TrimSpace(user)
	auth = strings.TrimSpace(strings.ToLower(auth))
	newSecret = strings.TrimSpace(newSecret)
	if name == "" || host == "" || user == "" {
		return errors.New("nom, hôte et identifiant sont requis")
	}
	if auth == "" {
		auth = config.SFTPAuthPassword
	}
	if auth != config.SFTPAuthPassword && auth != config.SFTPAuthKey {
		return fmt.Errorf("méthode d'authentification inconnue : %q (password | key)", auth)
	}
	if port <= 0 {
		port = config.SFTPDefaultPort
	}
	dek, err := s.sessionDEK()
	if err != nil {
		return err
	}
	defer zero(dek)
	s.ioMu.Lock()
	defer s.ioMu.Unlock()
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if cfg.FindSFTP(name) == nil {
		return ErrNoSFTP
	}
	kr, err := keyring.Load()
	if err != nil {
		return err
	}
	// Secret : nouveau si fourni, sinon on relit l'actuel au trousseau. Même logique pour la phrase de
	// clé (si l'auth reste par clé et qu'aucune nouvelle phrase n'est donnée, on garde l'actuelle).
	secret, passphrase := newSecret, newPassphrase
	if secret == "" {
		if secret, err = kr.GetToken(dek, sftpKeyID(name)); err != nil || secret == "" {
			return errors.New("secret actuel introuvable ; saisissez-en un nouveau")
		}
		if passphrase == "" {
			passphrase, _ = kr.GetPassword(dek, sftpKeyID(name))
		}
	}
	if auth != config.SFTPAuthKey {
		passphrase = "" // l'auth par mot de passe n'a pas de phrase de clé
	}
	// Re-test. WebDAV (URL http[s]) : test HTTPS, pas d'empreinte d'hôte. SFTP : dial + re-capture TOFU.
	webDAV := strings.HasPrefix(strings.ToLower(host), "http://") || strings.HasPrefix(strings.ToLower(host), "https://")
	var hostKey, connProto string
	if webDAV {
		// Même garde qu'à la création : app-password WebDAV trimmé (anti-401 sur collage avec espace/retour).
		secret = strings.TrimSpace(secret)
		auth, passphrase, connProto = config.SFTPAuthPassword, "", "webdav"
		ctx, cancel := wdCtx()
		terr := webdav.New(host, user, secret, "situlab").TestConnection(ctx)
		cancel()
		if terr != nil {
			return fmt.Errorf("échec de connexion WebDAV à %s (%s) : %w", host, user, terr)
		}
	} else {
		cl, hk, derr := sftp.Dial(host, port, user, auth, secret, passphrase, "")
		if derr != nil {
			return fmt.Errorf("échec de connexion SFTP à %s@%s:%d : %w", user, host, port, derr)
		}
		_ = cl.Close()
		hostKey = hk
	}
	if err := kr.SetToken(dek, sftpKeyID(name), host, nil, secret); err != nil {
		return fmt.Errorf("écriture du secret dans le trousseau impossible : %w", err)
	}
	if err := kr.SetPassword(dek, sftpKeyID(name), passphrase); err != nil && passphrase != "" {
		return fmt.Errorf("écriture de la phrase de clé impossible : %w", err)
	}
	for i := range cfg.SFTPConns {
		if strings.EqualFold(cfg.SFTPConns[i].Name, name) {
			cfg.SFTPConns[i].Host = host
			cfg.SFTPConns[i].Port = port
			cfg.SFTPConns[i].User = user
			cfg.SFTPConns[i].Auth = auth
			cfg.SFTPConns[i].RootDir = config.SFTPCleanPath(rootDir)
			cfg.SFTPConns[i].HostKey = hostKey
			cfg.SFTPConns[i].Proto = connProto
		}
	}
	s.resignPolicy(cfg)
	if err := cfg.Save(); err != nil {
		return err
	}
	s.publish(cfg)
	return nil
}

// sftpClientFor construit un client SFTP authentifié pour une connexion nommée (session déverrouillée
// requise : le secret est déchiffré du trousseau). La clé d'hôte attendue est VÉRIFIÉE.
func (s *Service) sftpClientFor(name string) (*sftp.Client, config.SFTPConn, error) {
	s.mu.Lock()
	s.lockedReload()
	scp := s.cfg.ResolveSFTP(name)
	s.mu.Unlock()
	if scp == nil {
		return nil, config.SFTPConn{}, ErrNoSFTP
	}
	sc := *scp
	dek, err := s.sessionDEK()
	if err != nil {
		return nil, sc, err
	}
	defer zero(dek)
	kr, err := keyring.Load()
	if err != nil {
		return nil, sc, err
	}
	secret, err := kr.GetToken(dek, sftpKeyID(sc.Name))
	if err != nil {
		return nil, sc, err
	}
	passphrase, _ := kr.GetPassword(dek, sftpKeyID(sc.Name)) // "" si aucune / clé par mot de passe
	cl, _, err := sftp.Dial(sc.Host, sc.EffectivePort(), sc.User, sc.AuthMethod(), secret, passphrase, sc.HostKey)
	if err != nil {
		return nil, sc, err
	}
	return cl, sc, nil
}

// SFTPHealthItem : santé d'une connexion SFTP (pour la pastille de santé en fenêtre, cycle 1.22).
type SFTPHealthItem struct {
	Name string `json:"name"`
	OK   bool   `json:"ok"`
	Err  string `json:"err,omitempty"`
}

// SFTPHealth teste chaque connexion SFTP (ouverture + fermeture, best-effort), en parallèle avec un
// délai de garde par connexion (même modèle que CloudHealth). Renvoie ErrLocked si la session est
// verrouillée (le secret est alors indisponible) ; sinon chaque item porte son état.
func (s *Service) SFTPHealth() ([]SFTPHealthItem, error) {
	conns := s.SFTPConns()
	out := make([]SFTPHealthItem, len(conns))
	var mu sync.Mutex
	locked := false
	var wg sync.WaitGroup
	for i, sc := range conns {
		wg.Add(1)
		go func(i int, name string) {
			defer wg.Done()
			cl, _, err := s.depotClientFor(name)
			if err != nil {
				if errors.Is(err, ErrLocked) {
					mu.Lock()
					locked = true
					mu.Unlock()
				}
				out[i] = SFTPHealthItem{Name: name, OK: false, Err: err.Error()}
				return
			}
			defer cl.Close()
			// Test effectif : lister la racine (SFTP = connexion déjà établie ; WebDAV = 1er aller-retour).
			if _, lerr := cl.List("/"); lerr != nil {
				out[i] = SFTPHealthItem{Name: name, OK: false, Err: lerr.Error()}
				return
			}
			out[i] = SFTPHealthItem{Name: name, OK: true}
		}(i, sc.Name)
	}
	wg.Wait()
	if locked {
		return nil, ErrLocked
	}
	return out, nil
}

// depotClientFor construit un client de dépôt (SFTP ou WebDAV selon la connexion). Pour WebDAV,
// l'URL de base porte déjà la racine jaillée côté serveur ; le secret (mot de passe) vient du trousseau.
func (s *Service) depotClientFor(name string) (depotFS, config.SFTPConn, error) {
	s.mu.Lock()
	s.lockedReload()
	scp := s.cfg.ResolveSFTP(name)
	s.mu.Unlock()
	if scp == nil {
		return nil, config.SFTPConn{}, ErrNoSFTP
	}
	sc := *scp
	if !sc.IsWebDAV() {
		cl, sc2, err := s.sftpClientFor(name)
		return cl, sc2, err // *sftp.Client satisfait depotFS
	}
	dek, err := s.sessionDEK()
	if err != nil {
		return nil, sc, err
	}
	defer zero(dek)
	kr, err := keyring.Load()
	if err != nil {
		return nil, sc, err
	}
	pass, err := kr.GetToken(dek, sftpKeyID(sc.Name))
	if err != nil {
		return nil, sc, err
	}
	return &webdavDepot{cl: webdav.New(sc.Host, sc.User, pass, "situlab")}, sc, nil
}

// SFTPList énumère le contenu d'un dossier distant (lecture, session déverrouillée). Chemin relatif à
// la racine de la connexion ; chaque entrée porte sa taille et sa DATE côté serveur.
func (s *Service) SFTPList(name, dir string) ([]sftp.Entry, error) {
	cl, sc, err := s.depotClientFor(name)
	if err != nil {
		return nil, err
	}
	defer cl.Close()
	return cl.List(sc.ResolveRemote(dir))
}

// SFTPPlan calcule, SANS rien écrire, ce qu'un dépôt ferait (créés / écrasés / ignorés, avec les dates).
// Pour la prévisualisation en fenêtre et le --dry-run de l'agent. Session déverrouillée requise.
func (s *Service) SFTPPlan(name, remoteDir string, src SFTPSource, onExist string) (*SFTPDepositReport, error) {
	return s.sftpDeposit(name, remoteDir, src, onExist, true)
}

// SFTPDeposit DÉPOSE réellement les fichiers (écriture → PIN de l'humain, publication en ligne). Ne
// supprime JAMAIS les fichiers distants absents de la source (jamais de dépôt destructif).
func (s *Service) SFTPDeposit(name, remoteDir string, src SFTPSource, onExist, pin string) (*SFTPDepositReport, error) {
	if err := s.authorizeSFTPAction(name, config.SFTPWrite, pin); err != nil {
		return nil, err
	}
	rep, err := s.sftpDeposit(name, remoteDir, src, onExist, false)
	if err == nil && src.Kind == "git" {
		// Publication git réussie : mémoriser la date pour l'afficher dans le mapping (best-effort).
		s.recordSFTPGitSync(name, remoteDir)
	}
	return rep, err
}

// recordSFTPGitSync mémorise, PAR DOSSIER, la date de la dernière publication git réussie (affichée
// dans le mapping « dépôts git liés »). Best-effort : une erreur n'invalide jamais le dépôt déjà fait.
func (s *Service) recordSFTPGitSync(name, remoteDir string) {
	s.ioMu.Lock()
	defer s.ioMu.Unlock()
	cfg, err := config.Load()
	if err != nil {
		return
	}
	if cfg.SetSFTPGitSync(name, remoteDir, time.Now().UTC().Format(time.RFC3339)) {
		if cfg.Save() == nil {
			s.publish(cfg)
		}
	}
}

// authorizeSFTPAction autorise une action WebDAV (dépôt / suppression) selon la POLITIQUE de la
// connexion (1.22.14) : « sans PIN » (autonome), « PIN » (comme une promotion de vitrine) ou
// « interdit » (refus avant toute fenêtre PIN, fail-closed). Lecture seule → refus avant tout.
func (s *Service) authorizeSFTPAction(name string, action config.SFTPAction, pin string) error {
	if s.ReadOnly() {
		return ErrReadOnly
	}
	sc, err := s.sftpConnByName(name)
	if err != nil {
		return err
	}
	switch sc.LevelFor(action) {
	case config.SFTPLevelNone:
		return nil
	case config.SFTPLevelForbid:
		return errors.New("action interdite par la politique de cette connexion WebDAV")
	default:
		return s.gatePIN(pin)
	}
}

// authorizeSFTPRead autorise une LECTURE WebDAV (GET fichier / manifeste, etc.) selon la classe Lecture
// de la connexion (1.24.3). « interdit » → refus avant tout (fail-closed, mure la classe côté agent) ;
// « PIN » → exige le PIN (l'utilisateur a durci la lecture) ; « sans PIN » (défaut) → la session
// déverrouillée suffit. Contrairement à authorizeSFTPAction, une lecture reste permise en mode LECTURE
// SEULE (lire ne mute rien).
func (s *Service) authorizeSFTPRead(name, pin string) error {
	sc, err := s.sftpConnByName(name)
	if err != nil {
		return err
	}
	switch sc.LevelFor(config.SFTPRead) {
	case config.SFTPLevelForbid:
		return errors.New("lecture interdite par la politique de cette connexion WebDAV")
	case config.SFTPLevelPIN:
		return s.gatePIN(pin)
	default: // none / inherit→none
		return nil
	}
}

// SFTPActionLevel renvoie le niveau de politique PIN d'une action WebDAV (dépôt/suppression) pour une
// connexion. Le démon s'en sert pour décider : exiger le PIN, l'accorder en autonomie (« none »), ou
// refuser avant toute fenêtre (« forbid »). Erreur si la connexion n'existe pas.
func (s *Service) SFTPActionLevel(name string, action config.SFTPAction) (config.SFTPOpLevel, error) {
	sc, err := s.sftpConnByName(name)
	if err != nil {
		return config.SFTPLevelInherit, err
	}
	return sc.LevelFor(action), nil
}

// sftpDeposit est le moteur commun plan/exécution. dryRun=true n'écrit rien.
func (s *Service) sftpDeposit(name, remoteDir string, src SFTPSource, onExist string, dryRun bool) (rep *SFTPDepositReport, err error) {
	switch onExist {
	case "", SFTPOnExistNewer:
		onExist = SFTPOnExistNewer
	case SFTPOnExistOverwrite, SFTPOnExistSkip:
	default:
		return nil, fmt.Errorf("stratégie inconnue : %q (newer | overwrite | skip)", onExist)
	}

	// Suivi VISUEL : on pousse chaque étape vers l'UI (événement "sftp:progress").
	send := func(p SFTPProgress) {
		p.Active, p.Conn, p.RemoteDir, p.DryRun = true, name, remoteDir, dryRun
		s.emitSFTP(p)
	}
	// Bilan final TOUJOURS émis (succès OU échec) : l'utilisateur voit l'issue et, le cas échéant, la raison.
	defer func() {
		fin := SFTPProgress{Phase: "done", Conn: name, RemoteDir: remoteDir, DryRun: dryRun, OK: err == nil}
		if rep != nil {
			fin.Created, fin.Overwritten, fin.Skipped, fin.Total, fin.Index = rep.Created, rep.Overwritten, rep.Skipped, rep.Total, rep.Total
		}
		if err != nil {
			fin.Err = err.Error()
		}
		s.emitSFTP(fin)
	}()

	root, cleanup, err := s.materializeSource(src, func(phase, detail string) { send(SFTPProgress{Phase: phase, Detail: detail}) })
	if err != nil {
		return nil, err
	}
	defer cleanup()
	files, err := collectFiles(root)
	if err != nil {
		return nil, err
	}

	send(SFTPProgress{Phase: "connect", Detail: "connexion au dépôt WebDAV…"})
	cl, sc, err := s.depotClientFor(name)
	if err != nil {
		return nil, err
	}
	defer cl.Close()

	base := sc.ResolveRemote(remoteDir)
	rep = &SFTPDepositReport{Conn: sc.Name, RemoteDir: base, Source: sourceLabel(src), DryRun: dryRun}
	total := len(files)
	send(SFTPProgress{Phase: "scan", Detail: fmt.Sprintf("%d fichier(s) à traiter", total), Total: total})

	for i, rel := range files {
		send(SFTPProgress{Phase: "upload", Index: i + 1, Total: total, File: filepath.ToSlash(rel),
			Created: rep.Created, Overwritten: rep.Overwritten, Skipped: rep.Skipped})
		localPath := filepath.Join(root, rel)
		fi, err := os.Stat(localPath)
		if err != nil {
			return nil, err
		}
		if fi.Size() > maxUploadBytes {
			return nil, fmt.Errorf("fichier trop volumineux : %s (%d octets)", rel, fi.Size())
		}
		remote := config.SFTPCleanPath(base + "/" + filepath.ToSlash(rel))
		rfi, exists, err := cl.Stat(remote)
		if err != nil {
			return nil, fmt.Errorf("lecture distante de %s impossible : %w", remote, err)
		}
		op := SFTPFileOp{Rel: filepath.ToSlash(rel), Remote: remote, Size: fi.Size(), LocalMod: fi.ModTime().UTC()}
		if exists {
			op.RemoteMod = rfi.ModTime
		}
		action := decideSFTPAction(exists, fi.ModTime().UTC(), rfi.ModTime, onExist)
		op.Action = action
		rep.Ops = append(rep.Ops, op)
		switch action {
		case "create":
			rep.Created++
		case SFTPOnExistOverwrite:
			rep.Overwritten++
		case SFTPOnExistSkip:
			rep.Skipped++
		}
		rep.Total++

		if dryRun || action == SFTPOnExistSkip {
			continue
		}
		content, err := os.ReadFile(localPath)
		if err != nil {
			return nil, err
		}
		if err := cl.MkdirAll(path.Dir(remote)); err != nil {
			return nil, fmt.Errorf("création du dossier distant %s impossible : %w", path.Dir(remote), err)
		}
		if err := cl.Put(remote, content, fi.ModTime()); err != nil {
			return nil, fmt.Errorf("envoi de %s impossible : %w", remote, err)
		}
	}
	return rep, nil
}

// decideSFTPAction tranche le sort d'un fichier selon la stratégie de collision. Fonction PURE (pas
// de réseau) : « create » si le distant n'existe pas ; sinon skip/overwrite selon onExist (« newer »
// = écraser seulement si la source est STRICTEMENT plus récente que le distant).
func decideSFTPAction(exists bool, localMod, remoteMod time.Time, onExist string) string {
	if !exists {
		return "create"
	}
	switch onExist {
	case SFTPOnExistSkip:
		return SFTPOnExistSkip
	case SFTPOnExistOverwrite:
		return SFTPOnExistOverwrite
	default: // newer
		if localMod.After(remoteMod) {
			return SFTPOnExistOverwrite
		}
		return SFTPOnExistSkip
	}
}

// materializeSource produit un dossier LOCAL de fichiers prêts à déposer. Pour une source git, extrait
// les fichiers suivis du ref (dépôt local déjà sur le poste, ou clone transitoire d'une URL publique).
func (s *Service) materializeSource(src SFTPSource, note func(phase, detail string)) (root string, cleanup func(), err error) {
	cleanup = func() {}
	if note == nil {
		note = func(string, string) {}
	}
	switch strings.TrimSpace(strings.ToLower(src.Kind)) {
	case "", "files":
		p := strings.TrimSpace(src.Path)
		fi, e := os.Stat(p)
		if e != nil {
			return "", cleanup, fmt.Errorf("source introuvable : %w", e)
		}
		if !fi.IsDir() {
			return "", cleanup, errors.New("la source « fichiers » doit être un dossier (sélectionnez le dossier de la maquette)")
		}
		return p, cleanup, nil
	case "git":
		repoDir := strings.TrimSpace(src.Path)
		if repoDir == "" {
			return "", cleanup, errors.New("dépôt git source requis (chemin local ou URL)")
		}
		var tmpClone string
		if !isLocalGitRepo(repoDir) {
			// URL distante → clone transitoire. Si l'hôte correspond à une instance connue de SituLab, on
			// l'authentifie avec SON jeton : un dépôt PRIVÉ déjà accessible via tes accès git devient
			// publiable, sans jamais exposer le jeton au serveur SFTP (il ne sert qu'au clone local, effacé).
			dir, e := os.MkdirTemp("", "situlab-sftp-clone-")
			if e != nil {
				return "", cleanup, e
			}
			tmpClone = dir
			token, github, baseURL := s.gitAuthForURL(repoDir)
			note("clone", "clonage du dépôt git…")
			if _, e := gitx.Clone(repoDir, tmpClone, token, github, baseURL); e != nil {
				_ = os.RemoveAll(tmpClone)
				return "", cleanup, fmt.Errorf("clone de %s impossible : %w", repoDir, e)
			}
			repoDir = tmpClone
		}
		tmpExport, e := os.MkdirTemp("", "situlab-sftp-export-")
		if e != nil {
			if tmpClone != "" {
				_ = os.RemoveAll(tmpClone)
			}
			return "", cleanup, e
		}
		ref := src.Ref
		if strings.TrimSpace(ref) == "" {
			ref = "HEAD"
		}
		note("export", "extraction de l'arbre git ("+ref+")…")
		if e := gitx.ExportRef(repoDir, src.Ref, tmpExport); e != nil {
			_ = os.RemoveAll(tmpExport)
			if tmpClone != "" {
				_ = os.RemoveAll(tmpClone)
			}
			return "", cleanup, e
		}
		cleanup = func() {
			_ = os.RemoveAll(tmpExport)
			if tmpClone != "" {
				_ = os.RemoveAll(tmpClone)
			}
		}
		return tmpExport, cleanup, nil
	default:
		return "", cleanup, fmt.Errorf("type de source inconnu : %q (files | git)", src.Kind)
	}
}

// isLocalGitRepo dit si p est un dossier existant sur le poste (donc traité comme dépôt git local,
// pas comme URL). Un dossier qui n'est pas un dépôt git fera échouer ExportRef avec un message clair.
func isLocalGitRepo(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

// collectFiles liste les fichiers réguliers sous root (chemins relatifs, triés), en excluant .git.
func collectFiles(root string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, e := filepath.Rel(root, p)
		if e != nil {
			return e
		}
		out = append(out, rel)
		return nil
	})
	sort.Strings(out)
	return out, err
}

func sourceLabel(src SFTPSource) string {
	if strings.EqualFold(src.Kind, "git") {
		ref := src.Ref
		if ref == "" {
			ref = "HEAD"
		}
		return "git:" + src.Path + "@" + ref
	}
	return "files:" + src.Path
}

// --- Dépôt lié à un dépôt git (v1.22.2) -----------------------------------------------------
// Une connexion SFTP peut être LIÉE à un dépôt git (son URL + une réf, « main » par défaut). La mise à
// jour en un clic publie l'arbre de cette réf vers la connexion. Un dépôt PRIVÉ hébergé sur une instance
// connue de SituLab est lisible grâce à SON jeton : le jeton ne sert qu'au clone local transitoire,
// jamais exposé au serveur SFTP de destination.

// gitAuthForURL résout les identifiants git (jeton d'instance) pour une URL de clone, SI son hôte
// correspond à une instance connue et UNIQUE. Sinon : pas de jeton (clone anonyme, dépôt public).
func (s *Service) gitAuthForURL(cloneURL string) (token string, github bool, baseURL string) {
	inst := s.instanceForHost(hostOf(cloneURL))
	if inst == "" {
		return "", false, ""
	}
	return s.connForPeek(inst)
}

// sftpConnByName renvoie une COPIE de la connexion SFTP nommée (nom vide = défaut), session rechargée.
func (s *Service) sftpConnByName(name string) (config.SFTPConn, error) {
	s.mu.Lock()
	s.lockedReload()
	scp := s.cfg.ResolveSFTP(name)
	s.mu.Unlock()
	if scp == nil {
		return config.SFTPConn{}, ErrNoSFTP
	}
	return *scp, nil
}

// SetSFTPGitLink attache (ou détache, gitURL vide) un dépôt git à une connexion SFTP. Ni secret ni hôte
// de destination ne changent → pas de re-signature de politique.
func (s *Service) SetSFTPGitLink(name, gitURL, gitRef string) error {
	if err := s.assertWritable(); err != nil {
		return err
	}
	s.ioMu.Lock()
	defer s.ioMu.Unlock()
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if !cfg.SetSFTPGitLink(name, gitURL, gitRef) {
		return ErrNoSFTP
	}
	if err := cfg.Save(); err != nil {
		return err
	}
	s.publish(cfg)
	return nil
}

// SetSFTPPINPolicy fixe la politique PIN d'une connexion WebDAV par CLASSE (lecture / publication /
// réorganisation / suppression ; vide = défaut). FENÊTRE UNIQUEMENT (l'humain décide) : re-signe la
// politique (fermeture P3).
func (s *Service) SetSFTPPINPolicy(name string, read, write, move, del config.SFTPOpLevel) error {
	if err := s.assertWritable(); err != nil {
		return err
	}
	s.ioMu.Lock()
	defer s.ioMu.Unlock()
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if !cfg.SetSFTPPINPolicy(name, read, write, move, del) {
		return ErrNoSFTP
	}
	s.resignPolicy(cfg)
	if err := cfg.Save(); err != nil {
		return err
	}
	s.publish(cfg)
	return nil
}

// sftpGitSource construit la source « depuis le dépôt git lié » d'une connexion. Erreur si rien n'est lié.
func (s *Service) sftpGitSource(name string) (SFTPSource, error) {
	sc, err := s.sftpConnByName(name)
	if err != nil {
		return SFTPSource{}, err
	}
	if !sc.HasGitLink() {
		return SFTPSource{}, errors.New("aucun dépôt git lié à cette connexion (renseignez son URL git dans ses réglages)")
	}
	return SFTPSource{Kind: "git", Path: sc.GitURL, Ref: sc.EffectiveGitRef()}, nil
}

// SFTPPlanFromGit simule la mise à jour d'une connexion depuis son dépôt git lié (rien n'est écrit).
func (s *Service) SFTPPlanFromGit(name, remoteDir, onExist string) (*SFTPDepositReport, error) {
	src, err := s.sftpGitSource(name)
	if err != nil {
		return nil, err
	}
	return s.SFTPPlan(name, remoteDir, src, onExist)
}

// SFTPUpdateFromGit DÉPOSE l'arbre du dépôt git lié (sa branche) vers la connexion (écriture → PIN).
// Dépôts privés OK via les jetons d'instance SituLab.
func (s *Service) SFTPUpdateFromGit(name, remoteDir, onExist, pin string) (*SFTPDepositReport, error) {
	src, err := s.sftpGitSource(name)
	if err != nil {
		return nil, err
	}
	return s.SFTPDeposit(name, remoteDir, src, onExist, pin)
}

// SFTPDelete supprime un fichier ou un dossier distant d'un dépôt WebDAV (écriture DESTRUCTIVE en ligne
// → PIN de l'humain, TOUJOURS). Geste EXPLICITE et volontaire, à l'opposé du dépôt — qui, lui, reste
// strictement additif (il n'efface jamais un distant absent de la source). FENÊTRE uniquement : la
// suppression n'est exposée ni à la CLI ni au MCP (un agent ne supprime pas des fichiers déjà publiés).
// La racine du dépôt ne peut jamais être supprimée. relPath est relatif à la racine de la connexion ;
// ResolveRemote l'emprisonne sous cette racine (aucune remontée « ../ »).
func (s *Service) SFTPDelete(name, relPath, pin string) error {
	if s.ReadOnly() {
		return ErrReadOnly
	}
	rel := config.SFTPCleanPath(relPath)
	if rel == "" || rel == "/" {
		return errors.New("refus : la racine du dépôt ne peut pas être supprimée")
	}
	if err := s.authorizeSFTPAction(name, config.SFTPDelete, pin); err != nil {
		return err
	}
	sc, err := s.sftpConnByName(name)
	if err != nil {
		return err
	}
	if !sc.IsWebDAV() {
		return errors.New("suppression indisponible sur une connexion SFTP héritée (WebDAV uniquement)")
	}
	dek, err := s.sessionDEK()
	if err != nil {
		return err
	}
	defer zero(dek)
	kr, err := keyring.Load()
	if err != nil {
		return err
	}
	pass, err := kr.GetToken(dek, sftpKeyID(sc.Name))
	if err != nil {
		return err
	}
	ctx, cancel := wdCtx()
	defer cancel()
	return webdav.New(sc.Host, sc.User, pass, "situlab").Delete(ctx, sc.ResolveRemote(relPath))
}
