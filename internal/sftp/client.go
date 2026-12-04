// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

// Package sftp est un client SFTP (SSH File Transfer) mince, au service de la PUBLICATION de fichiers
// par SituLab (déposer une maquette HTML, les fichiers d'un spoke…). SFTP SEULEMENT : aucun FTP en
// clair (souveraineté). La clé d'hôte est VÉRIFIÉE (empreinte SHA256) : « trust on first use » à la
// première connexion (l'empreinte est mémorisée dans la config), refus si elle change ensuite (MITM).
//
// Le secret (mot de passe ou clé privée) est fourni par le cœur APRÈS déverrouillage du trousseau par
// le PIN ; il ne vit jamais ici au repos. Ce paquet ne connaît ni la config ni le trousseau.
package sftp

import (
	"errors"
	"fmt"
	"net"
	"os"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

// dialTimeout borne la connexion TCP + poignée de main SSH (serveur injoignable, pare-feu).
const dialTimeout = 20 * time.Second

// Entry décrit une entrée distante (fichier ou dossier) avec sa taille et sa date de modification —
// la date du serveur, que l'humain compare à la source avant de décider d'écraser.
type Entry struct {
	Name    string    `json:"name"`
	Path    string    `json:"path"`
	IsDir   bool      `json:"is_dir"`
	Size    int64     `json:"size"`
	ModTime time.Time `json:"mod_time"`
}

// Client enveloppe une session SSH + SFTP ouverte. À fermer avec Close.
type Client struct {
	ssh *ssh.Client
	sc  *sftp.Client
}

// ErrHostKeyChanged : la clé d'hôte présentée ne correspond pas à l'empreinte mémorisée. Connexion
// refusée (possible interception). L'humain doit vérifier le serveur, puis réaccepter en fenêtre.
var ErrHostKeyChanged = errors.New("la clé d'hôte du serveur a changé — connexion refusée (vérifiez le serveur)")

// Dial ouvre une connexion SFTP.
//
//   - auth="password" : secret = mot de passe du compte ; passphrase ignorée.
//   - auth="key"      : secret = clé privée SSH (PEM) ; passphrase = phrase de la clé (vide si aucune).
//
// expectHostKey est l'empreinte SHA256 attendue (« SHA256:… »). Vide = première connexion : on ACCEPTE
// la clé présentée et on la renvoie (2ᵉ retour) pour que l'appelant la mémorise. Non vide = on EXIGE la
// correspondance, sinon ErrHostKeyChanged.
func Dial(host string, port int, user, auth, secret, passphrase, expectHostKey string) (*Client, string, error) {
	am, err := authMethod(auth, secret, passphrase)
	if err != nil {
		return nil, "", err
	}
	var accepted string
	cb := func(_ string, _ net.Addr, key ssh.PublicKey) error {
		fp := ssh.FingerprintSHA256(key)
		accepted = fp
		if expectHostKey == "" {
			return nil // TOFU : première connexion, on mémorise
		}
		if fp != expectHostKey {
			return ErrHostKeyChanged
		}
		return nil
	}
	cfg := &ssh.ClientConfig{
		User:            user,
		Auth:            []ssh.AuthMethod{am},
		HostKeyCallback: cb,
		HostKeyAlgorithms: []string{
			ssh.KeyAlgoED25519, ssh.KeyAlgoRSASHA256, ssh.KeyAlgoRSASHA512,
			ssh.KeyAlgoECDSA256, ssh.KeyAlgoECDSA384, ssh.KeyAlgoECDSA521,
		},
		Timeout: dialTimeout,
	}
	addr := net.JoinHostPort(host, fmt.Sprintf("%d", port))
	sshCli, err := ssh.Dial("tcp", addr, cfg)
	if err != nil {
		// Une erreur de clé d'hôte remonte telle quelle (message clair pour l'humain).
		if errors.Is(err, ErrHostKeyChanged) {
			return nil, accepted, ErrHostKeyChanged
		}
		return nil, accepted, fmt.Errorf("connexion SSH à %s impossible : %w", addr, err)
	}
	sc, err := sftp.NewClient(sshCli)
	if err != nil {
		_ = sshCli.Close()
		return nil, accepted, fmt.Errorf("ouverture du canal SFTP impossible : %w", err)
	}
	return &Client{ssh: sshCli, sc: sc}, accepted, nil
}

// authMethod construit la méthode d'authentification SSH selon le type choisi.
func authMethod(auth, secret, passphrase string) (ssh.AuthMethod, error) {
	if auth == "key" {
		if secret == "" {
			return nil, errors.New("clé privée SSH requise")
		}
		var signer ssh.Signer
		var err error
		if passphrase != "" {
			signer, err = ssh.ParsePrivateKeyWithPassphrase([]byte(secret), []byte(passphrase))
		} else {
			signer, err = ssh.ParsePrivateKey([]byte(secret))
		}
		if err != nil {
			return nil, fmt.Errorf("clé privée SSH illisible : %w", err)
		}
		return ssh.PublicKeys(signer), nil
	}
	if secret == "" {
		return nil, errors.New("mot de passe requis")
	}
	return ssh.Password(secret), nil
}

// Close ferme proprement le canal SFTP puis la session SSH.
func (c *Client) Close() error {
	var first error
	if c.sc != nil {
		first = c.sc.Close()
	}
	if c.ssh != nil {
		if err := c.ssh.Close(); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// TestConnection vérifie que le serveur répond (stat du répertoire de travail).
func (c *Client) TestConnection() error {
	_, err := c.sc.Getwd()
	return err
}

// List énumère le contenu d'un dossier distant (tri des dossiers d'abord non garanti : l'appelant
// présente comme il veut).
func (c *Client) List(dir string) ([]Entry, error) {
	fis, err := c.sc.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(fis))
	for _, fi := range fis {
		out = append(out, Entry{
			Name:    fi.Name(),
			Path:    joinRemote(dir, fi.Name()),
			IsDir:   fi.IsDir(),
			Size:    fi.Size(),
			ModTime: fi.ModTime().UTC(),
		})
	}
	return out, nil
}

// Stat renvoie l'entrée distante et un booléen d'existence. Une absence n'est PAS une erreur
// (exists=false, err=nil) ; toute autre erreur est remontée.
func (c *Client) Stat(p string) (Entry, bool, error) {
	fi, err := c.sc.Stat(p)
	if err != nil {
		if os.IsNotExist(err) {
			return Entry{}, false, nil
		}
		return Entry{}, false, err
	}
	return Entry{Name: fi.Name(), Path: p, IsDir: fi.IsDir(), Size: fi.Size(), ModTime: fi.ModTime().UTC()}, true, nil
}

// MkdirAll crée un dossier distant et tous ses parents manquants (idempotent).
func (c *Client) MkdirAll(dir string) error { return c.sc.MkdirAll(dir) }

// Put écrit (crée ou remplace) un fichier distant à partir d'octets, puis aligne sa date de
// modification sur modTime (best-effort : certains serveurs refusent setstat, on n'échoue pas pour ça).
func (c *Client) Put(remotePath string, content []byte, modTime time.Time) error {
	f, err := c.sc.Create(remotePath) // tronque si existant
	if err != nil {
		return err
	}
	if _, err := f.Write(content); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if !modTime.IsZero() {
		_ = c.sc.Chtimes(remotePath, time.Now(), modTime) // best-effort
	}
	return nil
}

// joinRemote joint un dossier et un nom en chemin POSIX (slashs), sans double slash.
func joinRemote(dir, name string) string {
	if dir == "" || dir == "/" {
		return "/" + name
	}
	if dir[len(dir)-1] == '/' {
		return dir + name
	}
	return dir + "/" + name
}
