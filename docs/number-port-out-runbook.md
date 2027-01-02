# Runbook — Port-out du +18787788940 (Twilio → US Mobile)

> **Décision 2027-01-02 — pause « vraie SIM » en attente du passeport.**
> Telegram refuse les numéros VoIP/CPaaS (preuve Telnyx MDR : SMS de blocage
> `85474` « Verification codes from messaging platforms are not supported on
> VoIP numbers »). Pour Telegram (et services exigeant un vrai mobile), on
> attend : **passeport à jour** + **redirection postale US → France** en place,
> puis **vraie SIM** (kit US Mobile déjà payé, ou autre opérateur mobile réel).
> En attendant : `+14129391569` (Telnyx) reste la ligne OTP/Tinder dans le VPC ;
> le fallback SMS cloud Twilio et le sélecteur Auto/SIM/Cloud sont en prod ;
> la nouvelle APK (miroir cloud → SMS natif) reste à installer (ADB à rebrancher).
>
> **Résultat 2026-12-28 — RÉSOLU via Telnyx (sans port-out ni US Mobile).**
> Le compte Telnyx (vérifié GitHub → Trial → Paid, adresse de service US à
> Wilmington) a permis d'acheter le numéro **`+14129391569`** (US local,
> libellé lookup **« Telnyx LLC »**), messaging profile `gafam-sms`
> (`4001a2bd-6207-4086-8f9c-5c1a9cec329b`) avec webhook
> `https://gafam.cloud/api/voice/telnyx-sms` → VPC.
> **Tinder accepte ce numéro** (contrairement à `+13024397036`, 302, libellé
> « Telnyx - Windstream - SVR », rejeté avec « Your phone carrier isn't
> supported » ; ce numéro a été supprimé). OTP Tinder reçu **complet** dans
> `gafam_twilio_sms` : `Your Tinder code is 490691 …` et numéro vérifié
> dans Tinder le 28/12. Coût : ~1,10 $/mois + 0,004 $/SMS entrant.
> Le `+18787788940` reste chez Twilio (utile pour la voix) ; le port-out
> vers US Mobile n'est plus nécessaire — la commande US Mobile (7,49 $) peut
> être annulée/laissée de côté, sauf si un vrai mobile US reste souhaité
> comme secours.
>
> ---
>
> Objectif initial (conservé pour historique) : transformer le numéro US Twilio `+18787788940` en **vraie ligne mobile**
> (US Mobile, réseaux Verizon/AT&T/T-Mobile) insérée dans le HONOR X8 5G (slot 2),
> pour recevoir les OTP (Tinder, sites IA) sans le filtre Twilio `30038`,
> puis les relayer au VPC via l'APK GAFAM. Le `0628782725` n'est jamais partagé.

## État actuel (2026-12-27)

- **Achat US Mobile confirmé** : commande « PRODUCT ACTIVATION » du 27 déc,
  **7,49 $** (trial 30 j « NUMBER TRANSFERS ONLY » 0 $ + Starter Kit 3,49 $
  après remise + livraison Standard 4 $). Carte saisie par l'utilisateur.
- **Adresse de livraison** : Gary WETZEL, 24A Trolley Sq, Wilmington, DE 19806, US
  (ami US). ⚠️ La validation USPS de US Mobile **efface le PMB « #1291 »**
  (essayé « #1291 » et « PMB 1291 » en ligne 2 : supprimés au save).
  Décision utilisateur : continuer sans le #1291 (réception par nom).
- **Expédition différée fêtes** : commandes après le 23 déc expédiées à partir
  du **4 jan** → kit chez l'ami ~**8–10 jan**, puis réexpédition vers la France.
- **Flow d'activation** (session `6b30b8d8d78b03c34c0cf7c0`) :
  `Customize my options` → réseau **Dark Star** → `Activate a Starter Kit` →
  **bloqué étape 3/6 « SIM card check » : ICCID 20 chiffres requis** (au dos
  de la SIM physique, pas encore reçue). Le flow est sauvegardé côté serveur,
  on le reprendra à réception du kit.
- **Réseau = Dark Star (AT&T)** : le device-check Warp ne propose que « Other »
  pour Honor (whitelist Verizon) ; le flow Dark Star saute le device-check.
  Trial disponible sur Warp/Dark Star uniquement (pas Light Speed).
- **Réception SMS en France = roaming natif** (WiFi Calling inutilisable :
  son activation exige d'être aux US). Voir « Étape 3 » ci-dessous —
  **l'ami US doit activer + provisionner la ligne aux US avant réexpédition**.
- CI backend verte (`a2f16c0`, run 50246399300) ; `gafam-api` recréé depuis
  l'image GHCR (stockage SMS Twilio + route `twilio-sms` en prod).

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
3. Réseau : **Dark Star (AT&T)** — choix arrêté le 2026-12-27 : le device-check
   Warp ne liste pas le Honor X8 5G (whitelist Verizon → « Other » seulement),
   alors que le flow Dark Star saute le device-check. Trial = Warp/Dark Star
   uniquement. Roaming natif Dark Star : 110+ destinations (30 data-only) ;
   **France à confirmer** via dashboard → Line → International Travel →
   Travel Planner une fois la ligne activée.
4. Adresse US requise pour l'E911 (standard US, adresse réelle : ami, hôtel,
   boîte de réexpédition — pas d'identité inventée).
5. SIM : **Starter Kit physique** (livraison **US uniquement** → adresse de
   l'ami US, puis réexpédition vers la France ; pas d'eSIM : voir ci-dessous).
   ⚠️ Le HONOR X8 5G (VNE-N41) n'a **pas d'eUICC** → SIM physique dans le
   **slot 2** (DSDS, slot libre), ou variante 9esim ci-dessous.
6. Ne **pas** résilier le numéro Twilio avant la fin du port. Le port US prend
   en général quelques jours ouvrés ; le numéro reste chez Twilio jusque-là.

### Variante 9esim (instantanée, sans courrier)

Carte nano-SIM programmable **9esim / Estk.me** (~25 $, eUICC + LPA interne,
cf. base de connaissances `03_ESIM_EUICC_ISIM_ET_PROVISIONING_GSMA.md`) :
télécharger le profil eSIM US Mobile via l'app Android 9esim, insérer la carte
dans le slot 2 du Honor. Même ligne, même numéro, pas d'attente postale.

## Étape 3 — Activation, provisioning US, puis réception SMS en France

> ⚠️ Contraintes vérifiées dans la doc officielle US Mobile le 2026-12-27 :
> 1. **WiFi Calling** : l'activation exige d'être **aux US** dans une zone de
>    couverture → inutilisable comme chemin principal depuis la France.
> 2. **Roaming natif** : « Your line must have domestic usage before roaming
>    will work » + « Roaming can only be turned on while your line is connected
>    to a US network » → **la ligne doit être activée ET utilisée aux US**
>    (data domestique) avant que le roaming fonctionne. Une ligne activée
>    hors des US ne roam jamais.
> 3. **Le trial n'inclut pas le roaming** et n'est pas éligible aux add-ons
>    roaming (réservés aux Unlimited Flex/Starter/Premium, By-the-Gig, et sur
>    Dark Star/Light Speed aux Light/Custom plans). Add-on roaming : **15 $**
>    (1 Go, 150 min, 150 SMS) ou 30 $ (5 Go, 500 min, 500 SMS) ; top-up
>    talk/text seul : 5 $ (100 min, 100 SMS). Unlimited Starter **annuel** :
>    roaming inclus (1 Go, 200 min, 250 SMS). Unlimited Premium : 20 Go inclus.

### Procédure (rôle de l'ami US indispensable)

1. **Réception du kit** chez l'ami (~8–10 jan). L'ami insère la SIM dans un
   téléphone **désimlocké** compatible AT&T (n'importe quel smartphone récent).
2. L'ami nous envoie **l'ICCID** (20 chiffres au dos de la SIM, photo suffit).
3. **Activation + port-in à distance** par nous dans le dashboard (flow repris
   à l'étape ICCID) : numéro `+18787788940`, carrier Twilio/Other, account
   `4e1705b7` (ou `26417057`), PIN `.env.voice`, CSR exacte Twilio Inc.
   → Dès le port déposé : `emergency_status` → `Inactive` côté Twilio.
4. **Provisioning US** (chez l'ami, SIM dans son téléphone) :
   - laisser la ligne s'enregistrer sur le réseau US, utiliser un peu de data ;
   - vérifier la couverture France : Line → International Travel → Travel
     Planner (Dark Star : 110+ destinations, 30 data-only) ;
   - config roaming additionnelle Dark Star si le dashboard la propose ;
   - **passer sur un forfait avec roaming** (le trial n'en a pas) : p.ex.
     Unlimited Starter annuel (roaming inclus) ou Light plan + add-on 15 $ ;
   - activer le roaming sur la ligne + **Data Roaming ON** sur le téléphone,
     VoLTE ON, sélection réseau automatique ;
   - **test SMS** : envoyer un SMS au `+18787788940` depuis un autre téléphone
     → doit arriver sur le téléphone de l'ami.
5. **Réexpédition de la SIM vers la France** (l'ami poste la nano-SIM).
6. **Honor X8 5G** : SIM dans le **slot 2**, Data Roaming ON, réseau auto.
   La ligne s'enregistre sur le partenaire français (Orange/SFR/Bouygues) ;
   les SMS arrivent nativement (pas besoin de VoLTE pour les SMS).
7. **Test final** : demander un code Tinder sur `+18787788940` → SMS complet
   reçu sur le Honor → l'APK GAFAM relaie au VPC → code visible sur gafam.cloud.

### Fallbacks

- **Roaming impossible en France** (couverture, appareil, forfait) : garder la
  SIM aux US dans le téléphone de l'ami + APK GAFAM dessus → relais SMS vers
  le VPC par Internet (même pipeline, zéro roaming). Le numéro reste joignable.
- WiFi Calling : seulement si activé un jour aux US sur un appareil compatible
  (Honor non listé → improbable).
- Le port US prend quelques jours ouvrés ; mi-janvier aucun gel fêtes
  ( Twilio : seuls 24–25 déc + 1er jan suspendus pour les ports US).
- Le trial 30 jours démarre vraisemblablement à l'**activation** (pas à
  l'achat) → pas de gaspillage pendant l'attente postale. À confirmer au
  moment de l'activation.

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
- **PMB #1291 effacé** par la validation USPS : risque de colis mal routé chez
  le forwarder. Décision utilisateur : continuer par nom. L'ami doit surveiller
  l'arrivée et confirmer avec le service de réexpédition si besoin.
- **Roaming France** : couverture Dark Star à confirmer (Travel Planner) ;
  provisioning domestique US obligatoire (rôle de l'ami) ; trial sans roaming
  → forfait payant requis avant la réexpédition (Starter annuel ou add-on 15 $).
- **Honor + AT&T** : VoLTE non garanti (appareil non listé chez Verizon/Warp ;
  Dark Star plus permissif). Les SMS fonctionnent même sans VoLTE → l'usage
  OTP reste possible. Data roaming : bandes LTE du Honor compatibles France.
- Le téléphone de l'ami doit être **désimlocké** pour le provisioning.
- Pendant le port, ne pas envoyer/recevoir d'OTP critiques sur ce numéro.
- Tinder peut de toute façon refuser certains numéros (rare sur du vrai mobile).