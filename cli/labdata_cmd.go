// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 APCOM Solutions SA

package cli

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"situlab/internal/core"
	"situlab/internal/daemon"
)

// cmdLabdata : passerelle DONNÉES médiée (lab.apcom 2.0, 1.24). L'agent de l'employé lit/écrit les données
// de SON projet « logiciel » À TRAVERS SituLab, qui porte la MÊME clé nominative WebDAV (mapping/version/
// retours/diffusion) — AUCUN nouveau secret, la clé ne lui est JAMAIS remise. agent.md (servi par lab à la
// racine du projet) reste SA source de vérité : commence par `labdata agent <slug>`. Lectures sans PIN ;
// écritures (create/update/delete) → politique PIN du dépôt WebDAV (comme sftp_deposit / retours_reply).
func cmdLabdata() *cobra.Command {
	c := &cobra.Command{
		Use:   "labdata",
		Short: "Données d'un projet logiciel (lab 2.0) : agent.md, santé, lire/écrire des enregistrements",
		Long: "Passerelle DONNÉES médiée (lab.apcom 2.0). SituLab relaie les appels CRUD vers le backend du\n" +
			"projet en injectant la clé nominative WebDAV (jamais remise à l'agent), cloisonné par projet.\n" +
			"Lis d'abord agent.md (`labdata agent <slug>`) : c'est la source de vérité (DATA_API, modèle, règles).",
	}

	// --- agent (servir agent.md, source de vérité) ---
	var agConn string
	agent := &cobra.Command{
		Use:   "agent <slug>",
		Short: "Sert agent.md du projet (source de vérité : DATA_API, modèle, règles d'accès). Lecture.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			d, err := svc.LabdataAgentDoc(agConn, args[0])
			if err != nil {
				return err
			}
			return emit(cmd, d, func() {
				w := cmd.OutOrStdout()
				if !d.Found {
					fmt.Fprintf(w, "Aucun agent.md à la racine du projet « %s » (%s).\n", d.Slug, d.Path)
					return
				}
				fmt.Fprint(w, d.Content)
				if !strings.HasSuffix(d.Content, "\n") {
					fmt.Fprintln(w)
				}
			})
		},
	}
	agent.Flags().StringVar(&agConn, "conn", "", "dépôt WebDAV (défaut : le dépôt par défaut)")

	// --- health (sonde du backend) ---
	var hConn string
	health := &cobra.Command{
		Use:   "health <slug>",
		Short: "Sonde le backend de données du projet (disponible / en démarrage). Lecture.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			h, err := svc.LabdataHealth(hConn, args[0])
			if err != nil {
				return err
			}
			return emit(cmd, h, func() {
				mark := "indisponible"
				if h.OK {
					mark = "disponible"
				}
				fmt.Fprintf(cmd.OutOrStdout(), "Backend « %s » : %s (%s)\n", h.Slug, mark, orDash(h.Status))
			})
		},
	}
	health.Flags().StringVar(&hConn, "conn", "", "dépôt WebDAV (défaut : le dépôt par défaut)")

	// --- list (enregistrements d'une collection) ---
	var lConn, lFilter, lSort string
	var lPage, lPerPage int
	list := &cobra.Command{
		Use:   "list <slug> <collection>",
		Short: "Liste les enregistrements d'une collection (page PocketBase). --filter / --sort / --page / --per-page. Lecture.",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			l, err := svc.LabdataList(lConn, args[0], args[1], lPage, lPerPage, lFilter, lSort)
			if err != nil {
				return err
			}
			return emit(cmd, l, func() {
				w := cmd.OutOrStdout()
				fmt.Fprintf(w, "%s / %s — %d enregistrement(s) (page %d/%d, %d par page)\n",
					l.Slug, l.Collection, l.TotalItems, l.Page, l.TotalPages, l.PerPage)
				for _, it := range l.Items {
					fmt.Fprintf(w, "  · %s\n", labdataLineFor(it))
				}
			})
		},
	}
	list.Flags().StringVar(&lConn, "conn", "", "dépôt WebDAV (défaut : le dépôt par défaut)")
	list.Flags().StringVar(&lFilter, "filter", "", "filtre PocketBase (ex. \"statut='actif'\")")
	list.Flags().StringVar(&lSort, "sort", "", "tri PocketBase (ex. \"-created\")")
	list.Flags().IntVar(&lPage, "page", 0, "numéro de page (0 = défaut serveur)")
	list.Flags().IntVar(&lPerPage, "per-page", 0, "taille de page (0 = défaut serveur)")

	// --- get (un enregistrement) ---
	var gConn string
	get := &cobra.Command{
		Use:   "get <slug> <collection> <id>",
		Short: "Affiche un enregistrement par identifiant (JSON brut). Lecture.",
		Args:  cobra.ExactArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			rec, err := svc.LabdataGet(gConn, args[0], args[1], args[2])
			if err != nil {
				return err
			}
			return emit(cmd, rec, func() { fmt.Fprintln(cmd.OutOrStdout(), labdataPretty(rec.Record)) })
		},
	}
	get.Flags().StringVar(&gConn, "conn", "", "dépôt WebDAV (défaut : le dépôt par défaut)")

	// --- create (écriture → PIN selon politique) ---
	var cConn, cData string
	var cFiles []string
	create := &cobra.Command{
		Use:   "create <slug> <collection>",
		Short: "Crée un enregistrement. --data '{\"champ\":valeur,…}' et/ou --file champ=@/chemin. Écriture : PIN.",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			files, err := parseLabdataFiles(cFiles)
			if err != nil {
				return err
			}
			if strings.TrimSpace(cData) == "" && len(files) == 0 {
				return fmt.Errorf("--data et/ou --file requis (champs de l'enregistrement)")
			}
			var rec *core.LabdataRecord
			if len(files) > 0 {
				rec, err = svc.LabdataCreateFiles(cConn, args[0], args[1], cData, files)
			} else {
				rec, err = svc.LabdataCreate(cConn, args[0], args[1], cData)
			}
			if err != nil {
				return err
			}
			return emit(cmd, rec, func() {
				fmt.Fprintf(cmd.OutOrStdout(), "Enregistrement créé dans « %s » : %s\n", rec.Collection, orDash(rec.ID))
			})
		},
	}
	create.Flags().StringVar(&cConn, "conn", "", "dépôt WebDAV (défaut : le dépôt par défaut)")
	create.Flags().StringVar(&cData, "data", "", "objet JSON des champs texte")
	create.Flags().StringArrayVar(&cFiles, "file", nil, "part fichier champ=@/chemin (répétable)")

	// --- update (écriture → PIN selon politique) ---
	var uConn, uData string
	var uFiles []string
	update := &cobra.Command{
		Use:   "update <slug> <collection> <id>",
		Short: "Met à jour un enregistrement. --data '{\"champ\":valeur,…}' et/ou --file champ=@/chemin. Écriture : PIN.",
		Args:  cobra.ExactArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			files, err := parseLabdataFiles(uFiles)
			if err != nil {
				return err
			}
			if strings.TrimSpace(uData) == "" && len(files) == 0 {
				return fmt.Errorf("--data et/ou --file requis (champs à modifier)")
			}
			var rec *core.LabdataRecord
			if len(files) > 0 {
				rec, err = svc.LabdataUpdateFiles(uConn, args[0], args[1], args[2], uData, files)
			} else {
				rec, err = svc.LabdataUpdate(uConn, args[0], args[1], args[2], uData)
			}
			if err != nil {
				return err
			}
			return emit(cmd, rec, func() {
				fmt.Fprintf(cmd.OutOrStdout(), "Enregistrement « %s » mis à jour dans « %s ».\n", orDash(rec.ID), rec.Collection)
			})
		},
	}
	update.Flags().StringVar(&uConn, "conn", "", "dépôt WebDAV (défaut : le dépôt par défaut)")
	update.Flags().StringVar(&uData, "data", "", "objet JSON des champs texte à modifier")
	update.Flags().StringArrayVar(&uFiles, "file", nil, "part fichier champ=@/chemin (répétable)")

	// --- delete (écriture → PIN selon politique) ---
	var dConn string
	del := &cobra.Command{
		Use:   "delete <slug> <collection> <id>",
		Short: "Supprime un enregistrement. Écriture : PIN selon la politique du dépôt.",
		Args:  cobra.ExactArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			res, err := svc.LabdataDelete(dConn, args[0], args[1], args[2])
			if err != nil {
				return err
			}
			return emit(cmd, res, func() {
				fmt.Fprintf(cmd.OutOrStdout(), "Enregistrement « %s » supprimé de « %s ».\n", res.ID, res.Collection)
			})
		},
	}
	del.Flags().StringVar(&dConn, "conn", "", "dépôt WebDAV (défaut : le dépôt par défaut)")

	// --- capabilities (manifeste de cadrage, lab 2.1) ---
	var capConn string
	capab := &cobra.Command{
		Use:   "capabilities <slug>",
		Short: "Manifeste de capacités du projet (collections, tiers d'accès, auth, limites, types). Lecture.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := svc.LabdataCapabilities(capConn, args[0])
			if err != nil {
				return err
			}
			return emit(cmd, c, func() { fmt.Fprintln(cmd.OutOrStdout(), labdataPretty(c.Raw)) })
		},
	}
	capab.Flags().StringVar(&capConn, "conn", "", "dépôt WebDAV (défaut : le dépôt par défaut)")

	// --- schema-request (proposer un changement de schéma ; l'humain approuve côté lab) ---
	var srConn, srData string
	schemaReq := &cobra.Command{
		Use:   "schema-request <slug>",
		Short: "Propose un changement de schéma (l'humain approuve côté lab). --data '{\"changes\":[…]}'. Écriture : PIN.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if strings.TrimSpace(srData) == "" {
				return fmt.Errorf("--data requis (objet JSON { \"changes\": [ … ] })")
			}
			sr, err := svc.LabdataSchemaRequest(srConn, args[0], srData)
			if err != nil {
				return err
			}
			return emit(cmd, sr, func() {
				fmt.Fprintf(cmd.OutOrStdout(), "Demande de schéma soumise pour « %s » : %s (statut %s). Approbation humaine côté lab.\n",
					sr.Slug, orDash(sr.ID), orDash(sr.Status))
			})
		},
	}
	schemaReq.Flags().StringVar(&srConn, "conn", "", "dépôt WebDAV (défaut : le dépôt par défaut)")
	schemaReq.Flags().StringVar(&srData, "data", "", "objet JSON de la demande { \"changes\": [ … ] } (requis)")

	// --- schema-status (suivre une demande) ---
	var ssConn string
	schemaStatus := &cobra.Command{
		Use:   "schema-status <slug> <id>",
		Short: "Suit l'avancement d'une demande de schéma (pending/applied/rejected/error). Lecture.",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			sr, err := svc.LabdataSchemaStatus(ssConn, args[0], args[1])
			if err != nil {
				return err
			}
			return emit(cmd, sr, func() {
				fmt.Fprintf(cmd.OutOrStdout(), "Demande « %s » : statut %s\n", sr.ID, orDash(sr.Status))
			})
		},
	}
	schemaStatus.Flags().StringVar(&ssConn, "conn", "", "dépôt WebDAV (défaut : le dépôt par défaut)")

	// --- file (récupérer un fichier d'un champ fichier ; écrit sur disque) ---
	var fConn, fOut string
	file := &cobra.Command{
		Use:   "file <slug> <collection> <id> <filename>",
		Short: "Récupère un fichier d'un enregistrement (écrit sur disque). --out chemin. Lecture.",
		Args:  cobra.ExactArgs(4),
		RunE: func(cmd *cobra.Command, args []string) error {
			out := strings.TrimSpace(fOut)
			if out == "" {
				out = args[3] // défaut : le nom du fichier dans le dossier courant
			}
			f, err := svc.LabdataFileGet(fConn, args[0], args[1], args[2], args[3], out)
			if err != nil {
				return err
			}
			return emit(cmd, f, func() {
				fmt.Fprintf(cmd.OutOrStdout(), "Fichier « %s » (%d octets) écrit : %s\n", f.Filename, f.Bytes, orDash(f.SavedTo))
			})
		},
	}
	file.Flags().StringVar(&fConn, "conn", "", "dépôt WebDAV (défaut : le dépôt par défaut)")
	file.Flags().StringVar(&fOut, "out", "", "chemin local de sauvegarde (défaut : le nom du fichier)")

	c.AddCommand(agent, health, list, get, create, update, del, capab, schemaReq, schemaStatus, file)
	return c
}

// parseLabdataFiles interprète les spécifications --file « champ=@/chemin » (le « @ » est optionnel).
func parseLabdataFiles(specs []string) ([]daemon.FileArg, error) {
	if len(specs) == 0 {
		return nil, nil
	}
	out := make([]daemon.FileArg, 0, len(specs))
	for _, s := range specs {
		i := strings.IndexByte(s, '=')
		if i <= 0 {
			return nil, fmt.Errorf("--file invalide %q : attendu champ=@/chemin", s)
		}
		field := strings.TrimSpace(s[:i])
		p := strings.TrimPrefix(strings.TrimSpace(s[i+1:]), "@")
		if field == "" || p == "" {
			return nil, fmt.Errorf("--file invalide %q : champ et chemin requis (champ=@/chemin)", s)
		}
		out = append(out, daemon.FileArg{Field: field, Path: p})
	}
	return out, nil
}

// labdataLineFor rend une ligne compacte pour un enregistrement de liste : id + un aperçu des champs.
func labdataLineFor(raw json.RawMessage) string {
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return oneLine(string(raw))
	}
	id, _ := m["id"].(string)
	delete(m, "id")
	rest, _ := json.Marshal(m)
	return fmt.Sprintf("%s  %s", orDash(id), oneLine(string(rest)))
}

// labdataPretty rend un enregistrement en JSON indenté (affichage terminal lisible).
func labdataPretty(raw json.RawMessage) string {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return string(raw)
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return string(raw)
	}
	return string(b)
}
