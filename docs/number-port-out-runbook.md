# Runbook — Port-out du +18787788940 (Twilio → US Mobile)

> Objectif : transformer le numéro US Twilio `+18787788940` en **vraie ligne mobile**
> (US Mobile, réseaux Verizon/AT&T/T-Mobile) insérée dans le HONOR X8 5G (slot 2),
> pour recevoir les OTP (Tinder, sites IA) sans le filtre Twilio `30038`,
> puis les relayer au VPC via l'APK GAFAM. Le `0628782725` n'est jamais partagé.

## Pourquoi (état vérifié le 2026-12-18)

- Twilio filtre les OTP entrants (`30038 OTP Message Body Filtered`) : le code est
  rédigé, le message marqué `failed`, le webhook jamais appelé. Compte Full +
  Trust Hub `twilio-approved` + Global Safe List : aucun effet. Pas de réglage
  self-service (API `/Settings` → 404).
- **Super SIM (Twilio IoT, racheté par KORE)** : pas de MSISDN public, SMS =
  commandes M2M uniquement → ne peut pas recevoir d'OTP tiers (doc KORE officielle).
- **Port-out Twilio : autorisé et documenté** (Help Center 223179588 / 223179668) :
  « Twilio generally allows its customers to port away purchased phone numbers ».
- Après le port, Twilio n'est plus l'opérateur du numéro → plus de filtre `30038`.
  Tinder voit un vrai numéro mobile US.

## Infos compte (ne pas committer de secrets)

| Champ | Valeur |
|---|---|
| End user | Gary Wetzel |
| Email compte | lixo.argent@gmail.com |
| Account SID | voir `.env.voice` → `TWILIO_ACCOUNT_SID` (non commité) |
| 8 derniers caractères (account number port) | `4e1705b7` |
| 8 derniers chiffres (si le carrier refuse les lettres) | `26417057` |
| Numéro | `+18787788940` (`PNf5b5d0d6f603d56683aa2e6633cb661e`) |
| Business name (ancien provider) | `Twilio, Inc.` |
| PIN | `.env.voice` → `TWILIO_PORT_OUT_PIN` (reçu le 2026-12-17, ticket **30734501**) |
| Adresse CSR (officielle, reçue de Twilio) | **Twilio Inc, 548 Market St #14510, San Francisco, CA 94104** |
| Account number (port) | `4e1705b7` ; si lettres refusées : `26417057` |
| Preuve de facturation | screenshot console Twilio montrant le numéro (pay-as-you-go, pas de facture) |

## Étape 1 — Email à porting@twilio.com ✅ FAIT

Envoyé le 2026-12-17 depuis lixo.argent@gmail.com. **Réponse reçue** (Shivam Sirohi,
Twilio Porting Team, ticket 30734501) avec PIN + CSR ci-dessus. Règles Twilio :

- **Garder le numéro actif** chez Twilio jusqu'à la fin du port (ne pas le supprimer).
- **Aucun transfert interne** entre comptes Twilio après dépôt du port.
- **Désactiver la config urgence** dès le port déposé : `emergency_status` → `Inactive`
  via API (actuellement `Active`, aucune adresse E911 configurée).
- LOA US : utiliser **exactement** les détails CSR fournis.
- **Calendrier fêtes** : ports US/CA/PR suspendus uniquement les jours fériés
  (24–25 déc, 1er jan) ; ports internationaux suspendus du 19 déc au 4 jan.
  → Déposer le port US **avant le 24 déc** pour un traitement rapide.

## Étape 2 — Inscription US Mobile avec port-in

1. `https://app.usmobile.com/dashboard/auth?signup=true` — créer le compte
   (email + mot de passe ; carte bancaire internationale acceptée, pas de SSN
   en prépayé).
2. Choisir **« Transfer my existing number »** (port-in), pas un nouveau numéro.
   - Numéro : `+18787788940`
   - Carrier actuel : `Twilio` (si absent de la liste : « Other »)
   - Account number : `4e1705b7` (ou `26417057` si lettres refusées)
   - PIN : `TWILIO_PORT_OUT_PIN` dans `.env.voice`
   - Nom : Gary Wetzel
   - Adresse CSR (LOA) : **Twilio Inc, 548 Market St #14510, San Francisco, CA 94104**
   - Si preuve de facturation demandée : screenshot de la console Twilio (onglet Numbers).
3. Réseau : **Warp (Verizon)** — éligible au **trial 30 jours gratuits** avec
   port-in, et WiFi Calling international. (Light Speed/T-Mobile = alternative ;
   Dark Star/AT&T : WiFi Calling limité aux US.)
4. Adresse US requise pour l'E911 (standard US, adresse réelle : ami, hôtel,
   boîte de réexpédition — pas d'identité inventée).
5. SIM : **Starter Kit physique** (livraison internationale) ou eSIM.
   ⚠️ Le HONOR X8 5G (VNE-N41) n'a **pas d'eUICC** → SIM physique dans le
   **slot 2** (DSDS, slot libre), ou variante 9esim ci-dessous.
6. Ne **pas** résilier le numéro Twilio avant la fin du port. Le port US prend
   en général quelques jours ouvrés ; le numéro reste chez Twilio jusque-là.

### Variante 9esim (instantanée, sans courrier)

Carte nano-SIM programmable **9esim / Estk.me** (~25 $, eUICC + LPA interne,
cf. base de connaissances `03_ESIM_EUICC_ISIM_ET_PROVISIONING_GSMA.md`) :
télécharger le profil eSIM US Mobile via l'app Android 9esim, insérer la carte
dans le slot 2 du Honor. Même ligne, même numéro, pas d'attente postale.

## Étape 3 — Activation + WiFi Calling

1. Insérer la SIM (slot 2), activer la ligne US Mobile.
2. Activer **WiFi Calling** (Paramètres → Réseau mobile → Appels WiFi).
   Depuis la France, la ligne s'enregistre via WiFi → SMS/OTP livrés sans
   couverture radio US.
3. Si le Honor n'est pas compatible WiFi Calling US Mobile : fallback =
   roaming international (réception SMS en roaming) ou la SIM dans un
   second appareil compatible / routeur 4G.
4. Test : demander un code Tinder sur `+18787788940` → le SMS doit arriver
   **en entier** (plus de `**Your Tinder code is**`).

## Étape 4 — Relais GAFAM (déjà en place)

- L'APK GAFAM sur le Honor relaie les SMS entrants au VPC (AES-GCM,
  `/api/auth/sms/`), le VPC extrait les codes (`sms_codes.go`) et les affiche
  sur `gafam.cloud`.
- Vérifier : table `gafam_sms` / codes OTP dans le dashboard après le test Tinder.
- Le forward Twilio (`gafam_twilio_sms`) devient sans objet pour ce numéro.

## Étape 5 — Après le port (nettoyage)

- Le numéro quitte Twilio : mettre à jour `/root/.env.voice` et `.env.voice`
  (`VOICE_TWILIO_NUMBER` etc.), retirer le webhook SMS du numéro côté Twilio
  (il disparaît de lui-même à la fin du port).
- Décision dialer navigateur : soit un nouveau numéro Twilio local (1,15 $/mois)
  pour le softphone cloud, soit tout depuis la vraie ligne US.
- Le solde Twilio (~20 $) reste utilisable (Verify, appels, nouveau numéro).
- Mettre à jour `docs/voice-relay-runbook.md` en conséquence.

## Risques / notes honnêtes

- Le port peut être rejeté si PIN/CSR incorrects → relancer avec les bonnes infos.
- WiFi Calling sur appareil non listé : pas garanti → prévoir le fallback roaming.
- Pendant le port, ne pas envoyer/recevoir d'OTP critiques sur ce numéro.
- Tinder peut de toute façon refuser certains numéros (rare sur du vrai mobile).