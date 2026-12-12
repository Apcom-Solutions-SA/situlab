// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package cli

import (
	"fmt"
	"os"
	"strings"

	"situlab/internal/config"
	"situlab/internal/core"

	"github.com/spf13/cobra"
)

// renderSFTPReport affiche le bilan d'un plan/dépôt SFTP en texte : récap + une ligne par fichier.
func renderSFTPReport(cmd *cobra.Command, rep *core.SFTPDepositReport) {
	w := cmd.OutOrStdout()
	mode := "DÉPÔT"
	if rep.DryRun {
		mode = "PLAN (simulation, rien n'est écrit)"
	}
	fmt.Fprintf(w, "%s — %s vers %s:%s\n", mode, rep.Source, rep.Conn, rep.RemoteDir)
	fmt.Fprintf(w, "%d fichier(s) : %d créé(s), %d écrasé(s), %d ignoré(s)\n", rep.Total, rep.Created, rep.Overwritten, rep.Skipped)
	for _, op := range rep.Ops {
		when := ""
		if !op.RemoteMod.IsZero() {
			when = "  (distant : " + op.RemoteMod.Format("2006-01-02 15:04") + ")"
		}
		fmt.Fprintf(w, "  %-9s %s%s\n", op.Action, op.Rel, when)
	}
}

// sftpShort renvoie le SHA court (12) d'un SHA complet.
func sftpShort(sha string) string {
	if len(sha) >= 12 {
		return sha[:12]
	}
	return sha
}

// orDash : valeur, ou « — » si vide.
func orDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "—"
	}
	return s
}

// renderVersionResult affiche le bilan d'une publication (ou simulation) de version de maquette.
func renderVersionResult(cmd *cobra.Command, res *core.SFTPVersionResult) {
	w := cmd.OutOrStdout()
	mode := "PUBLIÉ"
	if res.DryRun {
		mode = "PLAN (simulation, rien n'est écrit)"
	}
	fmt.Fprintf(w, "%s — version « %s » du projet « %s » sur %s\n", mode, res.Ref, res.Slug, res.Conn)
	fmt.Fprintf(w, "  réf source : %s  (commit %s)\n", res.SourceRef, sftpShort(res.SHA))
	fmt.Fprintf(w, "  dépôt distant : %s  (%d fichier(s))\n", res.RemoteDir, res.Deposited)
	if res.IsCurrent {
		fmt.Fprintln(w, "  version courante (HEAD)")
	}
	if !res.DryRun {
		reg := "NON"
		if res.Registered {
			reg = "oui"
		}
		fmt.Fprintf(w, "  enregistrée auprès de lab : %s\n", reg)
	}
	if res.Note != "" {
		fmt.Fprintf(w, "  note : %s\n", res.Note)
	}
}

// cmdSFTP : dépôts SFTP — serveurs de PUBLICATION de fichiers (maquettes HTML autonomes, fichiers d'un
// spoke). SFTP seul (jamais de FTP en clair). Parcourir = lecture ; déposer = écriture → PIN TOUJOURS
// (publication en ligne). La source d'un dépôt : des fichiers physiques, ou l'arbre d'un dépôt git.
func cmdSFTP() *cobra.Command {
	c := &cobra.Command{Use: "sftp", Short: "Dépôts SFTP : publier des fichiers (maquettes HTML, arbre d'un spoke) sur un serveur"}

	// --- add ---
	var adHost, adUser, adAuth, adRoot, adPass, adKeyFile, adPassphrase string
	var adPort int
	add := &cobra.Command{
		Use:   "add <nom>",
		Short: "Connecte un serveur SFTP (session requise ; clé d'hôte mémorisée à la 1ʳᵉ connexion).",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			secret := adPass
			if adAuth == "key" {
				if adKeyFile == "" {
					return fmt.Errorf("--keyfile requis pour l'authentification par clé")
				}
				b, err := os.ReadFile(adKeyFile)
				if err != nil {
					return fmt.Errorf("lecture de la clé privée impossible : %w", err)
				}
				secret = string(b)
			} else if secret == "" {
				p, err := promptSecret("Mot de passe SFTP pour " + adUser + " : ")
				if err != nil {
					return err
				}
				secret = p
			}
			if err := svc.AddSFTP(args[0], adHost, adPort, adUser, adAuth, adRoot, secret, adPassphrase); err != nil {
				return err
			}
			return emit(cmd, map[string]string{"status": "ok", "sftp": args[0]}, func() {
				fmt.Fprintf(cmd.OutOrStdout(), "Dépôt SFTP « %s » connecté (clé d'hôte mémorisée).\n", args[0])
			})
		},
	}
	add.Flags().StringVar(&adHost, "host", "", "hôte du serveur SFTP")
	add.Flags().IntVar(&adPort, "port", 22, "port SSH")
	add.Flags().StringVar(&adUser, "user", "", "identifiant SSH")
	add.Flags().StringVar(&adAuth, "auth", "password", "authentification : password | key")
	add.Flags().StringVar(&adRoot, "root", "/", "dossier racine distant (préfixe de tous les chemins)")
	add.Flags().StringVar(&adPass, "password", "", "mot de passe (auth=password ; sinon demandé)")
	add.Flags().StringVar(&adKeyFile, "keyfile", "", "fichier de clé privée SSH (auth=key)")
	add.Flags().StringVar(&adPassphrase, "passphrase", "", "phrase de la clé privée (auth=key, si protégée)")

	// --- list ---
	list := &cobra.Command{
		Use: "list", Short: "Liste les dépôts SFTP configurés", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cs, err := svc.SFTPConns()
			if err != nil {
				return err
			}
			return emit(cmd, cs, func() {
				if len(cs) == 0 {
					fmt.Fprintln(cmd.OutOrStdout(), "Aucun dépôt SFTP.")
					return
				}
				for _, sc := range cs {
					def := ""
					if sc.Default {
						def = " (défaut)"
					}
					// WebDAV : pas de port SSH ni de racine « :22 » fictifs (le transport est HTTPS/443).
					// On affiche l'URL telle quelle, comme la fenêtre. SFTP hérité : forme host:port + racine.
					if sc.IsWebDAV() {
						fmt.Fprintf(cmd.OutOrStdout(), "%s — %s@%s [WebDAV]%s\n", sc.Name, sc.User, sc.Host, def)
					} else {
						fmt.Fprintf(cmd.OutOrStdout(), "%s — %s@%s:%d racine %s [%s]%s\n", sc.Name, sc.User, sc.Host, sc.EffectivePort(), sc.EffectiveRoot(), sc.AuthMethod(), def)
					}
				}
			})
		},
	}

	// --- mapping (dossiers ↔ dépôts git, lu depuis le serveur) ---
	var mapConn string
	mapping := &cobra.Command{
		Use:   "mapping",
		Short: "Mapping des dossiers de dépôt accessibles ↔ dépôts git liés (lu depuis le serveur, ex. lab.apcom)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			m, err := svc.SFTPGitMapping(mapConn)
			if err != nil {
				return err
			}
			return emit(cmd, m, func() {
				w := cmd.OutOrStdout()
				if !m.Supported {
					fmt.Fprintf(w, "Pas de mapping git sur « %s »", m.Conn)
					if m.Note != "" {
						fmt.Fprintf(w, " — %s", m.Note)
					}
					fmt.Fprintln(w)
					return
				}
				fmt.Fprintf(w, "%s (%s v%s) — accès « %s », portée %s\n", m.Conn, m.Service, m.Version, m.Account, m.Scope)
				if len(m.Projects) == 0 {
					fmt.Fprintln(w, "  (aucun projet accessible)")
					return
				}
				for _, p := range m.Projects {
					dir := p.Dir
					if dir == "" {
						dir = "(racine)"
					}
					git := "— pas de dépôt git lié"
					if p.GitURL != "" {
						git = p.GitURL + "@" + p.GitRef
						if p.KnownInstance != "" {
							git += "  [instance « " + p.KnownInstance + " » : clone privé via jeton]"
						}
					}
					fmt.Fprintf(w, "  %-24s %-10s %s\n", dir, p.Visibility, git)
				}
			})
		},
	}
	mapping.Flags().StringVar(&mapConn, "conn", "", "dépôt SFTP (défaut : le dépôt par défaut)")

	// --- links (index INVERSE : dépôt git → où il est publié en ligne, agrégé sur toutes les connexions) ---
	links := &cobra.Command{
		Use:   "links",
		Short: "Index inverse : pour chaque dépôt git, le(s) dépôt(s) WebDAV où il est publié (connexion, dossier, dernière publication)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ls, err := svc.SFTPGitLinks()
			if err != nil {
				return err
			}
			return emit(cmd, ls, func() {
				w := cmd.OutOrStdout()
				if len(ls) == 0 {
					fmt.Fprintln(w, "Aucun dépôt git relié à un dossier WebDAV.")
					return
				}
				for _, l := range ls {
					dir := l.Dir
					if dir == "" {
						dir = "(racine)"
					}
					when := "jamais publié"
					if l.Published {
						when = "publié"
						if l.LastGitSync != "" {
							when += " le " + l.LastGitSync
						}
					}
					inst := ""
					if l.KnownInstance != "" {
						inst = "  [instance « " + l.KnownInstance + " »]"
					}
					fmt.Fprintf(w, "%s@%s → %s:%s  (%s)%s\n", l.OwnerRepo, l.GitRef, l.Conn, dir, when, inst)
				}
			})
		},
	}

	remove := &cobra.Command{
		Use: "remove <nom>", Short: "Supprime un dépôt SFTP (et son secret)", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := svc.RemoveSFTP(args[0]); err != nil {
				return err
			}
			return emit(cmd, map[string]string{"status": "ok"}, func() { fmt.Fprintf(cmd.OutOrStdout(), "Dépôt SFTP « %s » supprimé.\n", args[0]) })
		},
	}

	def := &cobra.Command{
		Use: "default <nom>", Short: "Définit le dépôt SFTP par défaut", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := svc.SetDefaultSFTP(args[0]); err != nil {
				return err
			}
			return emit(cmd, map[string]string{"status": "ok"}, func() { fmt.Fprintf(cmd.OutOrStdout(), "Défaut : %s\n", args[0]) })
		},
	}

	// --- ls ---
	var lsConn string
	ls := &cobra.Command{
		Use: "ls [dossier]", Short: "Liste un dossier distant (taille + date de chaque fichier)", Args: cobra.RangeArgs(0, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := "/"
			if len(args) == 1 {
				dir = args[0]
			}
			es, err := svc.SFTPList(lsConn, dir)
			if err != nil {
				return err
			}
			return emit(cmd, es, func() {
				for _, e := range es {
					kind := "f"
					if e.IsDir {
						kind = "d"
					}
					fmt.Fprintf(cmd.OutOrStdout(), "%s  %10d  %s  %s\n", kind, e.Size, e.ModTime.Format("2006-01-02 15:04"), e.Path)
				}
			})
		},
	}
	ls.Flags().StringVar(&lsConn, "conn", "", "dépôt SFTP (défaut : le dépôt par défaut)")

	// Source + stratégie, partagés par plan et deposit.
	addSourceFlags := func(cmd *cobra.Command, conn, fromFiles, fromGit, ref, onExist *string, fromLink *bool) {
		cmd.Flags().StringVar(conn, "conn", "", "dépôt SFTP (défaut : le dépôt par défaut)")
		cmd.Flags().StringVar(fromFiles, "from-files", "", "source : dossier local de fichiers à déposer")
		cmd.Flags().StringVar(fromGit, "from-git", "", "source : dépôt git (chemin local, ou URL ; un dépôt privé d'une instance connue est publiable via son jeton)")
		cmd.Flags().BoolVar(fromLink, "from-link", false, "source : le dépôt git LIÉ à la connexion (--conn), sur sa branche (défaut main)")
		cmd.Flags().StringVar(ref, "ref", "", "source git : branche/tag/commit (défaut HEAD ; main pour --from-link)")
		cmd.Flags().StringVar(onExist, "on-exist", "newer", "si le fichier distant existe : newer | overwrite | skip")
	}
	// resolveLink lit l'URL + la réf du dépôt git LIÉ à une connexion, côté client (via la liste des
	// connexions) : aucune nouvelle opération du démon. Nom vide = connexion par défaut.
	resolveLink := func(conn string) (url, ref string, err error) {
		cs, err := svc.SFTPConns()
		if err != nil {
			return "", "", err
		}
		var sc *config.SFTPConn
		for i := range cs {
			if strings.EqualFold(cs[i].Name, conn) || (conn == "" && cs[i].Default) {
				sc = &cs[i]
				break
			}
		}
		if sc == nil && conn == "" && len(cs) > 0 {
			sc = &cs[0]
		}
		if sc == nil {
			return "", "", fmt.Errorf("dépôt SFTP introuvable : %q", conn)
		}
		if strings.TrimSpace(sc.GitURL) == "" {
			return "", "", fmt.Errorf("aucun dépôt git lié à « %s » (liez-le dans la fenêtre : Réglages ▸ Connexions SFTP)", sc.Name)
		}
		ref = strings.TrimSpace(sc.GitRef)
		if ref == "" {
			ref = "main"
		}
		return sc.GitURL, ref, nil
	}
	resolveSource := func(fromFiles, fromGit string) (kind, path string, err error) {
		switch {
		case fromFiles != "" && fromGit != "":
			return "", "", fmt.Errorf("choisissez UNE source : --from-files OU --from-git")
		case fromFiles != "":
			return "files", fromFiles, nil
		case fromGit != "":
			return "git", fromGit, nil
		default:
			return "", "", fmt.Errorf("source requise : --from-files <dossier>, --from-git <dépôt|url>, ou --from-link")
		}
	}
	// --- plan (dry-run) ---
	var plConn, plFiles, plGit, plRef, plOn string
	var plLink bool
	plan := &cobra.Command{
		Use: "plan <dossier-distant>", Short: "Simule un dépôt (créés / écrasés / ignorés, avec les dates) — n'écrit rien", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			kind, src, ref := "", "", plRef
			var err error
			if plLink {
				src, ref, err = resolveLink(plConn)
				kind = "git"
			} else {
				kind, src, err = resolveSource(plFiles, plGit)
			}
			if err != nil {
				return err
			}
			rep, err := svc.SFTPPlan(plConn, args[0], kind, src, ref, plOn)
			if err != nil {
				return err
			}
			return emit(cmd, rep, func() { renderSFTPReport(cmd, rep) })
		},
	}
	addSourceFlags(plan, &plConn, &plFiles, &plGit, &plRef, &plOn, &plLink)

	// --- deposit (écriture → PIN) ---
	var dpConn, dpFiles, dpGit, dpRef, dpOn string
	var dpLink bool
	deposit := &cobra.Command{
		Use: "deposit <dossier-distant>", Short: "Dépose les fichiers sur le serveur (PIN requis). Jamais de suppression distante.", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			kind, src, ref := "", "", dpRef
			var err error
			if dpLink {
				src, ref, err = resolveLink(dpConn)
				kind = "git"
			} else {
				kind, src, err = resolveSource(dpFiles, dpGit)
			}
			if err != nil {
				return err
			}
			rep, err := svc.SFTPDeposit(dpConn, args[0], kind, src, ref, dpOn)
			if err != nil {
				return err
			}
			return emit(cmd, rep, func() { renderSFTPReport(cmd, rep) })
		},
	}
	addSourceFlags(deposit, &dpConn, &dpFiles, &dpGit, &dpRef, &dpOn, &dpLink)

	// --- version (publier une version de maquette : dépôt .versions/<ref> + enregistrement lab) ---
	var verConn, verRef string
	var verDry bool
	version := &cobra.Command{
		Use:   "version <slug>",
		Short: "Publie une version de maquette (dépose .versions/<ref> + enregistre auprès de lab). --dry-run pour simuler.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if verDry {
				res, err := svc.SFTPPlanVersion(verConn, args[0], verRef)
				if err != nil {
					return err
				}
				return emit(cmd, res, func() { renderVersionResult(cmd, res) })
			}
			res, err := svc.SFTPPublishVersion(verConn, args[0], verRef)
			if err != nil {
				return err
			}
			return emit(cmd, res, func() { renderVersionResult(cmd, res) })
		},
	}
	version.Flags().StringVar(&verConn, "conn", "", "dépôt WebDAV (défaut : le dépôt par défaut)")
	version.Flags().StringVar(&verRef, "ref", "", "réf à publier : tag/branche/commit (défaut : la réf liée au projet)")
	version.Flags().BoolVar(&verDry, "dry-run", false, "simuler : résout la réf et le chemin, rien n'est écrit ni enregistré")

	// --- versions (index des versions connues de lab) ---
	var vxConn string
	versions := &cobra.Command{
		Use:   "versions <slug>",
		Short: "Liste les versions connues de lab pour un projet (réconciliation)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			idx, err := svc.SFTPVersions(vxConn, args[0])
			if err != nil {
				return err
			}
			return emit(cmd, idx, func() {
				w := cmd.OutOrStdout()
				fmt.Fprintf(w, "Projet « %s » — version courante : %s\n", idx.Slug, orDash(idx.CurrentRef))
				if len(idx.Versions) == 0 {
					fmt.Fprintln(w, "  (aucune version enregistrée)")
					return
				}
				for _, v := range idx.Versions {
					cur := ""
					if v.IsCurrent {
						cur = "  (courante)"
					}
					lbl := ""
					if v.Label != "" {
						lbl = "  — " + v.Label
					}
					fmt.Fprintf(w, "  %-14s %s%s%s\n", v.Ref, v.CommittedAt, lbl, cur)
				}
			})
		},
	}
	versions.Flags().StringVar(&vxConn, "conn", "", "dépôt WebDAV (défaut : le dépôt par défaut)")

	c.AddCommand(add, list, mapping, links, remove, def, ls, plan, deposit, version, versions, diffusionCmd())
	return c
}

// diffusionCmd : diffusion d'une maquette vers un domaine externe (contrat lab.apcom 1.2.1, 1.22.19). lab
// exécute la publication SFTP ; SituLab pousse/consulte la CONFIG d'accès. Trois gestes : digest (défaut),
// show <slug> (détail + journal), set <slug> (enregistrer/MAJ un accès ; secret → PIN).
func diffusionCmd() *cobra.Command {
	var dgConn string
	c := &cobra.Command{
		Use:   "diffusion",
		Short: "Diffusion d'une maquette vers un domaine externe (config d'accès SFTP côté lab)",
		Long:  "Pousse/consulte la configuration de diffusion SFTP d'un projet vers son domaine (ex. situememoring → situememoring.com).\nLa publication elle-même se déclenche depuis lab. Sans sous-commande : digest des diffusions de la connexion.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			dg, err := svc.SFTPDiffusionDigest(dgConn)
			if err != nil {
				return err
			}
			return emit(cmd, dg, func() {
				w := cmd.OutOrStdout()
				if len(dg.Projects) == 0 {
					fmt.Fprintln(w, "Aucun projet avec diffusion sur cette connexion.")
					return
				}
				fmt.Fprintf(w, "Diffusions (%d) :\n", len(dg.Projects))
				for _, p := range dg.Projects {
					fmt.Fprintf(w, "  %-20s → %-24s [%s]\n", p.Slug, orDash(p.Domain), orDash(p.Status))
				}
			})
		},
	}
	c.Flags().StringVar(&dgConn, "conn", "", "dépôt WebDAV (défaut : le dépôt par défaut)")

	var shConn string
	show := &cobra.Command{
		Use:   "show <slug>",
		Short: "Config détaillée + journal des publications d'un projet",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			d, err := svc.SFTPDiffusionProject(shConn, args[0])
			if err != nil {
				return err
			}
			return emit(cmd, d, func() { renderDiffusion(cmd, d) })
		},
	}
	show.Flags().StringVar(&shConn, "conn", "", "dépôt WebDAV (défaut : le dépôt par défaut)")

	var stConn, stDomain, stHost, stUser, stAuth, stSecretFile, stPassFile, stPass, stPath string
	var stPort int
	set := &cobra.Command{
		Use:   "set <slug>",
		Short: "Enregistre/met à jour un accès de diffusion (le secret, s'il est fourni, est scellé côté lab ; PIN requis)",
		Long: "Enregistre ou met à jour l'accès SFTP de diffusion d'un projet vers son domaine.\n" +
			"MAJ partielle : sans --secret-file, le secret existant est conservé (on peut ne changer que --path, --domain, etc.).\n" +
			"Le secret (mot de passe ou clé privée) se lit depuis un FICHIER (--secret-file), jamais inline, pour ne pas fuiter dans l'historique.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg := core.SFTPDiffusionConfig{
				Domain: stDomain, Host: stHost, Port: stPort, User: stUser, Auth: stAuth,
				Passphrase: stPass, RemotePath: stPath,
			}
			if stSecretFile != "" {
				b, err := os.ReadFile(stSecretFile)
				if err != nil {
					return fmt.Errorf("lecture du secret : %w", err)
				}
				cfg.Secret = strings.TrimRight(string(b), "\r\n")
			}
			if stPassFile != "" {
				b, err := os.ReadFile(stPassFile)
				if err != nil {
					return fmt.Errorf("lecture de la phrase : %w", err)
				}
				cfg.Passphrase = strings.TrimRight(string(b), "\r\n")
			}
			d, err := svc.SFTPSetDiffusion(stConn, args[0], cfg)
			if err != nil {
				return err
			}
			return emit(cmd, d, func() { renderDiffusion(cmd, d) })
		},
	}
	set.Flags().StringVar(&stConn, "conn", "", "dépôt WebDAV (défaut : le dépôt par défaut)")
	set.Flags().StringVar(&stDomain, "domain", "", "domaine cible (sans schéma ni chemin, ex. exemple.com)")
	set.Flags().StringVar(&stHost, "host", "", "hôte SFTP du serveur cible")
	set.Flags().IntVar(&stPort, "port", 0, "port SFTP (défaut serveur : 22)")
	set.Flags().StringVar(&stUser, "user", "", "compte SFTP de déploiement (dédié, restreint)")
	set.Flags().StringVar(&stAuth, "auth", "", "authentification : password | key")
	set.Flags().StringVar(&stSecretFile, "secret-file", "", "fichier contenant le secret (clé privée ou mot de passe) ; absent = conserver l'existant")
	set.Flags().StringVar(&stPassFile, "passphrase-file", "", "fichier contenant la phrase de la clé privée")
	set.Flags().StringVar(&stPass, "passphrase", "", "phrase de la clé privée (préférez --passphrase-file)")
	set.Flags().StringVar(&stPath, "path", "", "docroot distant (ex. /var/www/exemple.com)")

	var pbConn, pbRef, pbBy string
	publish := &cobra.Command{
		Use:   "publish <slug>",
		Short: "Déclenche la publication de la maquette vers son domaine (lab exécute l'envoi SFTP ; PIN selon la politique du dépôt)",
		Long: "Déclenche, côté lab, l'envoi SFTP de la maquette vers le domaine configuré (miroir du docroot : dépose + élague).\n" +
			"--ref vise une version précise (défaut : la version courante). Synchrone : rend le bilan (envoyés / élagués) quand c'est fini.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			res, err := svc.SFTPPublishDiffusion(pbConn, args[0], pbRef, pbBy)
			if err != nil {
				return err
			}
			return emit(cmd, res, func() { renderPublishResult(cmd, res) })
		},
	}
	publish.Flags().StringVar(&pbConn, "conn", "", "dépôt WebDAV (défaut : le dépôt par défaut)")
	publish.Flags().StringVar(&pbRef, "ref", "", "version à publier (défaut : la version courante)")
	publish.Flags().StringVar(&pbBy, "by", "", "libellé de l'auteur du déploiement (optionnel)")

	c.AddCommand(show, set, publish)
	return c
}

// renderPublishResult affiche le bilan d'un déclenchement de publication (statut + compteurs).
func renderPublishResult(cmd *cobra.Command, res *core.DiffusionPublishResult) {
	w := cmd.OutOrStdout()
	p := res.Publication
	verdict := "échec"
	if res.OK || p.Status == "ok" {
		verdict = "publié"
	}
	fmt.Fprintf(w, "Projet « %s » — %s\n", res.Slug, verdict)
	fmt.Fprintf(w, "  version   : %s %s\n", orDash(p.Tag), p.Ref)
	fmt.Fprintf(w, "  bilan     : %d envoyé(s) · %d élagué(s)\n", p.Uploaded, p.Pruned)
	fmt.Fprintf(w, "  le        : %s  par %s\n", orDash(p.At), orDash(p.By))
	if p.Message != "" {
		fmt.Fprintf(w, "  message   : %s\n", p.Message)
	}
	if res.Diffusion != nil {
		fmt.Fprintf(w, "  domaine   : %s  [%s]\n", orDash(res.Diffusion.Domain), orDash(res.Diffusion.Status))
	}
}

// renderDiffusion affiche la config de diffusion d'un projet + le journal des publications.
func renderDiffusion(cmd *cobra.Command, d *core.SFTPDiffusion) {
	w := cmd.OutOrStdout()
	fmt.Fprintf(w, "Projet « %s » — diffusion\n", d.Slug)
	fmt.Fprintf(w, "  domaine     : %s\n", orDash(d.Domain))
	fmt.Fprintf(w, "  sftp        : %s@%s:%d  (%s)\n", orDash(d.SFTP.User), orDash(d.SFTP.Host), d.SFTP.Port, orDash(d.SFTP.Auth))
	fmt.Fprintf(w, "  docroot     : %s\n", orDash(d.RemotePath))
	fmt.Fprintf(w, "  secret      : %s", yesNo(d.SecretSet))
	if d.PassphraseSet {
		fmt.Fprint(w, "  (phrase posée)")
	}
	fmt.Fprintln(w)
	fmt.Fprintf(w, "  statut      : %s  (réf courante : %s)\n", orDash(d.Status), orDash(d.CurrentRef))
	if d.Published != nil && (d.Published.Ref != "" || d.Published.Tag != "") {
		fmt.Fprintf(w, "  publié      : %s %s  le %s  par %s\n", orDash(d.Published.Tag), d.Published.Ref, orDash(d.Published.At), orDash(d.Published.By))
	}
	if d.LastStatus != "" || d.LastMessage != "" {
		fmt.Fprintf(w, "  dernier     : %s %s\n", orDash(d.LastStatus), d.LastMessage)
	}
	if len(d.Publications) > 0 {
		fmt.Fprintf(w, "  journal (%d) :\n", len(d.Publications))
		for _, p := range d.Publications {
			fmt.Fprintf(w, "    %-19s %-10s %s %s  %s\n", orDash(p.At), orDash(p.Status), orDash(p.Tag), p.Ref, p.Message)
		}
	}
}

// yesNo : « oui » / « non ».
func yesNo(b bool) string {
	if b {
		return "oui"
	}
	return "non"
}
