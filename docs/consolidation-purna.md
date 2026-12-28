# Consolidation — après Pūrṇa : cartographie et rangement (2026-12-28)

> Revue de recul demandée le 2026-12-28. Ce document ne propose pas de nouvelle
> feature : il range ce qui existe et situe les briques évoquées dans la
> grammaire du Nœud (manifest 19) et le sceau Pūrṇa (manifest 29).

## 1. Ce qui existe aujourd'hui (inventaire brut)

| Couche | Réalité mesurée |
|---|---|
| **Nœud (VPC)** | Go `vpc-relay` : **174 routes** `net/http`, SQLite (~29 tables : `gafam_sms`, `gafam_mms`, `gafam_contacts`, `gafam_outbox`, `gafam_credentials`, `gafam_cron`, `gafam_envelopes`, `gafam_links`, `gafam_inbox`, `gafam_calls`, `gafam_twilio_sms`, `moksa_missions`, `daksina_runs`, `log_days`, `gafam_embeddings`…), 5150 HTTP + 5151 TLS |
| **Peripheral** | APK Android `com.gafam.relay` (SMS/MMS/RCS-relais, outbox, edge inference ONNX, logs, contacts) sur Honor X8 5G |
| **Surfaces** | Dashboard SvelteKit (`gafam.cloud`) : Chats, Contacts, QuestBoard, Suparna, Browser (Vātāyana), Sandbox (Yantraśālā), Vault, Federation, Dakṣiṇā, Voice (Twilio), Logs, Settings, SMS Manager, RemoteControl (scrcpy) ; Manager Tauri macOS |
| **Esprits / agents** | Suparna L1 (Qwen3-0.6B GGUF), Edge L2 (ONNX tel), L3 cloud, kāraka (outils), Mokṣa (quêtes), Saṃyojaka (orchestrateur), Dakṣiṇā (auto-amélioration via opencode headless + PR) |
| **Sidecars** | `gafam-browser`, `gafam-chromium`, `gafam-sandbox`, `gafam-qwen`, `gafam-opencode`, `gafam-mcp` (wake on demand) |
| **Métabolisme** | Dakṣiṇā (offrandes → crédits → PR), Phalaka (V2, missions physiques) — spécifiés |
| **Téléphonie** | Twilio (voix navigateur + `+18787788940` filtré 30038) ; Telnyx (`+14129391569`, OTP SMS complets → VPC depuis le 2026-12-28) |
| **Manifestes** | 31 fichiers `.md` (1→30 + annexes Mokṣa) |

## 2. La grammaire du Nœud (manifest 19) et la règle Pūrṇa (29)

```
SURFACES (minces)          → lire /state · déposer /intents
NŒUD (VPC, permanent)      → /state /intents /auth /links /feed + Vault + agents
PERIPHERALS (bras)         → APK/Galet : SIM, SMS, capteurs, position, paiements
```

**Pūrṇa** : le périmètre V1 est scellé. Toute idée passe le triple filtre :
(1) faisable avec l'existant ? (2) supprime-t-elle quelque chose ? (3) sans
elle, le nœud cesse-t-il de remplacer le téléphone au quotidien ?
Verbes permis : **consolider, réparer, polir, élaguer, habiter, transmettre**.

**V2 (Phalaka)** : tout ce qui sort du nœud (monde physique) reste souverain,
signé, sous le sceau d'un humain.

## 3. Les briques évoquées, rangées dans la grammaire

### 3.1 L'appel comme « surface vocale » (le téléphone qui parasite le réseau)

- **Ce n'est pas un nouveau système** : c'est une **Surface** (manifest 19) qui
  dépose des `/intents` et lit `/state`. Même API que le web et l'APK.
- **Chemin quasi gratuit** : ta box (Freebox SIP, cf. dossier `04_VOIP_*`) ou un
  DID Telnyx → Asterisk/TeXML sur le VPC → réponse. Appeler un fixe FR depuis un
  forfait mobile FR est inclus ; le VPC paie au pire ~0,002–0,007 $/min chez
  Telnyx. **« Parasite » = utiliser la ligne que tu paies déjà comme transport
  d'intents.**
- **Sans crédits inutiles** : DTMF d'abord (menu/approbations, coût nul), STT/TTS
  seulement à la demande, silence = pas de transcription. Le LLM n'est appelé
  que sur une intention détectée (L1 Suparna pour router, L3 pour le lourd).
- Usages : dicter une mission, approuver/refuser une quête `waiting_approval`,
  écouter le résumé du jour, laisser un mémo vocal (→ Vault), rappel sortant.
- À activer côté Telnyx : `connection_id` voix/TeXML app sur le numéro (pas
  encore configuré) ; côté Freebox : SIP → Asterisk (RAM VPC serrée, wake on
  demand).

### 3.2 Le pulse de présence (position minimale)

- **Peripheral → `/state.presence`** : un heartbeat émet **seulement** :
  `{at, geohash, accuracy_m, source, battery?}` — « la position et pas plus,
  voire moins » (geohash grossier ou LAC/CID plutôt que GPS si on veut moins).
- Opt-in, fréquence basse, TTL court, jamais partagé hors nœud. Sert à
  l'anticipation (contexte maison/dehors, trajets, rappels), pas à surveiller
  autrui. Aucun lien avec la triangulation radio (illégale sans autorisation) :
  c'est de l'auto-localisation de ton propre appareil.

### 3.3 La carte avec de l'argent (portefeuille borné de l'agent)

- **V2 « mains physiques »** : le portefeuille est un peripheral/outil
  (`payments.*` kāraka) — carte virtuelle/prépayée **séparée de la carte
  principale**, plafonnée.
- Garde-fous : plafond par transaction et par jour, marchands autorisés, `ask`
  (approbation humaine) au-dessus d'un seuil ou pour tout nouveau marchand,
  ledger SQLite, reçus dans le Vault, gel instantané, audit.
- Permet à un agent local (NOCA, browser) d'agir réellement (achat, réservation,
  API payante) sans lui donner accès à ta banque. Réutilisable plus tard par
  Phalaka/Dakṣiṇā (escrow/crédits).
- Candidat à évaluer : Stripe Issuing / cartes virtuelles jetables (Revolut,
  Qonto, Privacy…) — un seul fournisseur, pas de dispersion.

### 3.4 Runtime d'agents local + auto-amélioration

- **Déjà là** : **Dakṣiṇā** = opencode headless dans le VPC (clone frais, tests
  Go/front, PR, auto-merge conditionnel, revue humaine). C'est déjà le
  « opencode/antigravity auto-structurant » du projet.
- **NOCA (NVIDIA/NOCA, vérifié)** : *Open Computer Agent* — agent computer-use
  CLI pour desktop, navigateur et terminal sur machines cibles isolées. C'est
  le candidat « bras d'exécution » pour agir réellement (web/desktop) → à
  brancher comme **sidecar wake-on-demand** (ou VM dédiée), pas empilé avec
  Vātāyana/Yantraśālā sans décider qui fait quoi.
- **Contrainte réelle** : VPC 1 vCPU, ~1 Go RAM (≈430 Mo libres), 4,9 Go disque
  libres. Un agent computer-use complet est lourd → le placer en sidecar ou sur
  une VM séparée ; ne pas faire tourner deux runtimes d'agents concurrents.
- **Modèles locaux** : L1 Qwen 0.6B (VPC) ; L2 ONNX (téléphone) ; un Mistral
  local « qui marche bien » demande plus de RAM → soit L2/edge, soit upgrade
  VPC, soit L3 cloud. Décider par rôle, pas par mode.

### 3.5 Mémoire active et « univers intérieur »

Trois couches, bornées, pour sortir du « bordel daily » :

| Couche | Contenu | Durée |
|---|---|---|
| **Self / Carnet du Nœud** (`gafam_self`) | identité, préférences, projets actifs, décisions, règles | curé, révisé |
| **Vault** | notes markdown + FTS5, missions, recherches | long terme, élagable |
| **Épisodique** | SMS, appels, pulses, paiements, logs | TTL court, agrégé |

Un **context pack** borné (self + top-k Vault + état du jour) est injecté dans
chaque agent ; le reste est cherché à la demande. La mémoire s'élague comme le
reste (Pūrṇa).

## 4. Plan de consolidation (« Opération Pūrṇa », sans nouvelle feature)

1. **Audit & inventaire** : routes/tables/composants/sidecars — marquer
   `vivant / dormant / mort` (logs, DB, tabs jamais ouverts).
2. **Élaguer** : supprimer routes mortes, onglets inutilisés, sidecars dormants,
   docs en double ; archiver le dossier de recherche temporaire après
   assimilation (ne pas jeter sans accord).
3. **Unifier le contrat Surface→Nœud** : exposer `/state` et `/intents`
   (manifest 19) au-dessus de l'existant ; web, APK/mobile et voix ne font que
   lire l'état / déposer des intents.
4. **Une seule mémoire** : self + Vault + épisodique TTL + context pack.
5. **Agents** : registre, permissions, budgets ; Saṃyojaka orchestrateur ;
   Mokṣa ; Dakṣiṇā ; NOCA en sidecar optionnel ; choix des modèles par rôle.
6. **Briques V2, une par une** (surface vocale → pulse → portefeuille), chacune
   passée au triple filtre et branchée sur les intents — jamais en parallèle.

## 5. Boussole

> Le projet est plein (Pūrṇa). Ce qui manque n'est pas une idée de plus, c'est
> du rangement et de l'habitation. La mesure reste : *le créateur vit-il avec
> le nœud, chaque jour, sans téléphone ?*
