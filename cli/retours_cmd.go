// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package cli

import (
	"fmt"
	"strings"

	"situlab/internal/core"

	"github.com/spf13/cobra"
)

// renderThread affiche un fil de retour en texte (sujet, ancrage page/version, statut, messages).
func renderThread(cmd *cobra.Command, t *core.RetourThread) {
	w := cmd.OutOrStdout()
	page := t.PagePath
	if page == "" {
		page = "(page ?)"
	}
	ver := t.VersionTag
	if ver == "" {
		ver = t.VersionRef
	}
	fmt.Fprintf(w, "[%s] %s — %s\n", orDash(string(t.ID)), orDash(t.Subject), orDash(t.StatusLabel))
	fmt.Fprintf(w, "  page %s · version %s%s · %d message(s) · %s\n",
		page, orDash(ver), boolMark(t.VersionCurrent, " (courante)"), t.MessagesCount, orDash(t.AuthorName))
	if t.HasAnnotation && t.Annotation != nil {
		if x0, y0, x1, y1, ok := t.Annotation.BBox(); ok {
			fmt.Fprintf(w, "  ✎ tracé client : %d trait(s), %d point(s), couleur(s) %s · zone ~ x %.2f–%.2f / y %.2f–%.2f (doc %d×%d, origine haut-gauche)\n",
				len(t.Annotation.Strokes), t.Annotation.Points(), orDash(strings.Join(t.Annotation.Colors(), ", ")), x0, x1, y0, y1, t.Annotation.W, t.Annotation.H)
		} else {
			fmt.Fprintln(w, "  ✎ tracé client présent (vide)")
		}
	} else if t.HasAnnotation {
		fmt.Fprintln(w, "  ✎ tracé client présent")
	}
	if len(t.Versions) > 0 {
		parts := make([]string, 0, len(t.Versions))
		for _, v := range t.Versions {
			lbl := v.Tag
			if lbl == "" {
				lbl = v.Ref
			}
			var marks []string
			if v.IsOrigin {
				marks = append(marks, "origine")
			}
			if v.IsCurrent {
				marks = append(marks, "courante")
			}
			if len(marks) > 0 {
				lbl += " (" + strings.Join(marks, ", ") + ")"
			}
			parts = append(parts, lbl)
		}
		fmt.Fprintf(w, "  versions : %s\n", strings.Join(parts, " · "))
	}
	for _, m := range t.Messages {
		img := ""
		if m.Image != "" {
			img = "  [capture]"
		}
		mver := ""
		if m.VersionTag != "" {
			mver = "  [v " + m.VersionTag + "]"
		} else if m.VersionRef != "" {
			mver = "  [v " + m.VersionRef + "]"
		}
		fmt.Fprintf(w, "    · %s (%s) : %s%s%s\n", orDash(m.AuthorName), orDash(m.AuthorKind), oneLine(m.Body), img, mver)
	}
}

// boolMark renvoie suffix si b, sinon "".
func boolMark(b bool, suffix string) string {
	if b {
		return suffix
	}
	return ""
}

// oneLine réduit un corps multi-lignes à une ligne lisible (aperçu terminal).
func oneLine(s string) string {
	s = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(s, "\r", " "), "\n", " "))
	if len([]rune(s)) > 160 {
		s = string([]rune(s)[:157]) + "…"
	}
	return s
}

// cmdRetours : retours clients de maquette (lab.apcom, 1.22.16). Consulter/filtrer (lecture), changer le
// statut et répondre (écriture → politique PIN de la connexion WebDAV). Une boucle : lire un retour,
// corriger la maquette (sftp deposit/version), répondre et clore.
func cmdRetours() *cobra.Command {
	c := &cobra.Command{Use: "retours", Short: "Retours clients de maquette (consulter, prendre en charge, répondre, clore)"}

	// --- scan (digest : projets porteurs de retours) ---
	var scanConn string
	scan := &cobra.Command{
		Use:   "scan",
		Short: "Projets porteurs de retours et compteurs par statut (lecture) — repère où il y a du travail",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			d, err := svc.RetoursDigest(scanConn)
			if err != nil {
				return err
			}
			return emit(cmd, d, func() {
				w := cmd.OutOrStdout()
				if !d.Supported {
					fmt.Fprintf(w, "Pas de retours sur « %s »", d.Conn)
					if d.Note != "" {
						fmt.Fprintf(w, " — %s", d.Note)
					}
					fmt.Fprintln(w)
					return
				}
				if len(d.Projects) == 0 {
					fmt.Fprintln(w, "Aucun projet avec des retours.")
					return
				}
				for _, p := range d.Projects {
					fmt.Fprintf(w, "%-20s %d ouvert(s) : %d nouveau, %d en cours, %d en attente · %d résolu, %d abandonné\n",
						p.Slug, p.Counts.Ouverts, p.Counts.Nouveau, p.Counts.EnCours, p.Counts.EnAttente, p.Counts.Resolu, p.Counts.Abandonne)
				}
			})
		},
	}
	scan.Flags().StringVar(&scanConn, "conn", "", "dépôt WebDAV (défaut : le dépôt par défaut)")

	// --- badge (total « nouveau » agrégé = charge maquette) ---
	badge := &cobra.Command{
		Use: "badge", Short: "Total des retours « nouveau » sur tous les dépôts WebDAV (charge maquette en cours)", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			b, err := svc.RetoursBadge()
			if err != nil {
				return err
			}
			return emit(cmd, b, func() {
				fmt.Fprintf(cmd.OutOrStdout(), "%d retour(s) nouveau(x) · %d ouvert(s) · %d projet(s)\n", b.Nouveau, b.Ouverts, b.Projets)
			})
		},
	}

	// --- list (fils d'un projet, filtrables) ---
	var lsConn, lsStatus, lsSince string
	list := &cobra.Command{
		Use:   "list <slug>",
		Short: "Fils de retour d'un projet, filtrables par statut (--status) et par date (--since). Lecture.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			t, err := svc.RetoursThreads(lsConn, args[0], lsStatus, lsSince)
			if err != nil {
				return err
			}
			return emit(cmd, t, func() {
				w := cmd.OutOrStdout()
				if len(t.Threads) == 0 {
					fmt.Fprintf(w, "Aucun retour pour « %s »%s.\n", t.Slug, labelSuffix(lsStatus))
					return
				}
				for i := range t.Threads {
					renderThread(cmd, &t.Threads[i])
				}
			})
		},
	}
	list.Flags().StringVar(&lsConn, "conn", "", "dépôt WebDAV (défaut : le dépôt par défaut)")
	list.Flags().StringVar(&lsStatus, "status", "", "filtrer : nouveau | en_cours | en_attente | resolu | abandonne")
	list.Flags().StringVar(&lsSince, "since", "", "ne garder que les fils actifs depuis cette date (ISO 8601)")

	// --- show (un fil) ---
	var showConn string
	show := &cobra.Command{
		Use: "show <id>", Short: "Affiche un fil de retour complet (messages, ancrage page/version). Lecture.", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			t, err := svc.RetourThread(showConn, args[0])
			if err != nil {
				return err
			}
			return emit(cmd, t, func() { renderThread(cmd, t) })
		},
	}
	show.Flags().StringVar(&showConn, "conn", "", "dépôt WebDAV (défaut : le dépôt par défaut)")

	// --- chain (projet WebDAV → dépôt git → spoke) ---
	var chConn string
	chain := &cobra.Command{
		Use:   "chain <slug>",
		Short: "Chaîne de contexte d'un projet WebDAV : dossier → dépôt git → spoke référent (et son fichier de lancement). Lecture.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ch, err := svc.WebDAVChain(chConn, args[0])
			if err != nil {
				return err
			}
			return emit(cmd, ch, func() {
				w := cmd.OutOrStdout()
				fmt.Fprintf(w, "projet WebDAV %s (%s)\n", orDash(ch.Slug), orDash(ch.ProjectName))
				fmt.Fprintf(w, "  → dépôt git : %s @%s\n", orDash(ch.GitURL), orDash(ch.GitRef))
				fmt.Fprintf(w, "  → projet SituLab : %s\n", orDash(ch.Project))
				fmt.Fprintf(w, "  → spoke référent : %s%s\n", orDash(ch.Spoke), func() string {
					if ch.SpokeRun != "" {
						return "  (ouvrir : situlab spoke open " + ch.Spoke + " → lire " + ch.SpokeRun + ")"
					}
					return ""
				}())
				if ch.LabAgentDoc != "" {
					fmt.Fprintf(w, "  → guide agent du lab : %s  (fonctionnement de la plateforme)\n", ch.LabAgentDoc)
				}
			})
		},
	}
	chain.Flags().StringVar(&chConn, "conn", "", "dépôt WebDAV (défaut : le dépôt par défaut)")

	// --- status (changer le statut : écriture → PIN selon politique) ---
	var stConn, stAuthor string
	status := &cobra.Command{
		Use:   "status <id> <statut>",
		Short: "Change le statut d'un fil (nouveau | en_cours | en_attente | resolu | abandonne). Écriture : PIN selon la politique du dépôt.",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			t, err := svc.RetourSetStatus(stConn, args[0], args[1], stAuthor)
			if err != nil {
				return err
			}
			return emit(cmd, t, func() {
				fmt.Fprintf(cmd.OutOrStdout(), "Retour « %s » → %s\n", args[0], orDash(t.StatusLabel))
			})
		},
	}
	status.Flags().StringVar(&stConn, "conn", "", "dépôt WebDAV (défaut : le dépôt par défaut)")
	status.Flags().StringVar(&stAuthor, "author", "", "auteur affiché (ex. « Agent Concordance »)")

	// --- reply (répondre : écriture → PIN selon politique) ---
	var rpConn, rpAuthor, rpStatus, rpBody, rpVersion string
	reply := &cobra.Command{
		Use:   "reply <id>",
		Short: "Répond à un fil (commentaire dev). --status pour clore en répondant. Écriture : PIN selon la politique du dépôt.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if strings.TrimSpace(rpBody) == "" {
				return fmt.Errorf("--body requis (le commentaire à publier)")
			}
			t, err := svc.RetourReply(rpConn, args[0], rpBody, rpStatus, rpAuthor, rpVersion)
			if err != nil {
				return err
			}
			return emit(cmd, t, func() {
				fmt.Fprintf(cmd.OutOrStdout(), "Réponse publiée sur « %s »%s.\n", args[0], boolMark(rpStatus != "", " → "+orDash(t.StatusLabel)))
			})
		},
	}
	reply.Flags().StringVar(&rpConn, "conn", "", "dépôt WebDAV (défaut : le dépôt par défaut)")
	reply.Flags().StringVar(&rpBody, "body", "", "contenu du commentaire dev (requis)")
	reply.Flags().StringVar(&rpStatus, "status", "", "clore/suspendre en répondant : nouveau | en_cours | en_attente | resolu | abandonne")
	reply.Flags().StringVar(&rpAuthor, "author", "", "auteur affiché (ex. « Agent Concordance »)")
	reply.Flags().StringVar(&rpVersion, "version", "", "réf de version traitée (alimente les versions du fil ; défaut : version de création)")

	c.AddCommand(scan, badge, list, show, chain, status, reply)
	return c
}

// labelSuffix décrit un filtre de statut pour un message « aucun retour ».
func labelSuffix(status string) string {
	if strings.TrimSpace(status) == "" {
		return ""
	}
	return " au statut « " + status + " »"
}
