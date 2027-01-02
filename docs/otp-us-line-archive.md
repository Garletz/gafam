# Archive — Ligne OTP US Telnyx `+14129391569` (état 2026-12-28)

> Fiche définitive de la ligne téléphonique US qui reçoit les OTP/SMS complets
> directement sur le VPC, sans téléphone, sans SIM, sans numéro français exposé.
> Remplace le plan initial « port-out Twilio → US Mobile » pour l'usage OTP.

## 1. Ce qui est en production

| Élément | Valeur |
|---|---|
| Numéro US (voix+SMS+MMS) | **`+14129391569`** (`1 412-939-1569`, Pittsburgh PA) |
| Opérateur / libellé lookup | **`Telnyx LLC`** — `nonFixedVoip` (Twilio Lookup) |
| Numéro Telnyx ID | `3124996345190942098` |
| Messaging profile | `gafam-sms` — `4001a2bd-6207-4086-8f9c-5c1a9cec329b` |
| Webhook (v2) | `https://gafam.cloud/api/voice/telnyx-sms` |
| Destinations autorisées (profil) | `US`, `FR` |
| Capacités SMS/MMS | `domestic_two_way: true`, MMS oui ; `international_inbound/outbound: false` |
| Compte Telnyx | niveau **Paid**, 2FA TOTP, pays d'origine = **US** (adresse de service Wilmington DE) |
| Solde Telnyx (2026-12-28) | **7,72 $** (crédit carte 10 $) |
| Coût récurrent | **1,00 $/mois** numéro + **0,10 $/mois** SMS/MMS + **0,004 $/SMS entrant** + frais opérateur (~0,0025–0,0045 $) |
| Test réel validé | Tinder : code `Your Tinder code is 490691 dwEzWOx6XSV` reçu **complet** en ~2 s, stocké dans `gafam_twilio_sms`, numéro **vérifié dans Tinder** |

### Flux (de bout en bout)

```
Tinder / service US (shortcode ou agrégateur)
        │ SS7/SIP
        ▼
Telnyx (USA) — héberge le numéro
        │ POST HTTPS JSON  +  telnyx-signature-ed25519 / telnyx-timestamp
        ▼
gafam.cloud (Worker Cloudflare) — route /api/voice/[action] → VPC
        ▼
VPC 46.101.144.151:5150 — POST /api/voice/telnyx-sms
  • vérif. Ed25519 (timestamp|rawBody, ±5 min)
  • message.received → INSERT dans gafam_twilio_sms (dédup par payload.id)
        ▼
GET /api/web/voice/twilio-sms (session) → onglet Voice (SMS reçus)
   + même table que les SMS Twilio ; extraction OTP possible via sms_codes.go
```

## 2. Où sont les secrets (jamais commités)

- Local : `.env.voice` (chmod 600) — `TELNYX_API_KEY`, `TELNYX_PUBLIC_KEY`,
  `TELNYX_NUMBER`, `TELNYX_NUMBER_ID`, `TELNYX_MESSAGING_PROFILE_ID`.
- VPC : `/root/.env.voice` — `TELNYX_PUBLIC_KEY` (vérification des webhooks).
- Modèle : `.env.voice.example` (sans valeurs).

## 3. Code livré (déjà sur `origin/main`)

| Fichier | Rôle |
|---|---|
| `vpc-relay/voice.go` | `validateTelnyxSignature` (Ed25519), `parseTelnyxSms`, `voiceTelnyxSmsHandler` |
| `vpc-relay/main.go` | route `POST /api/voice/telnyx-sms` |
| `vpc-relay/voice_test.go` | tests signature (valide, altérée, périmée, clé vide) + parsing webhook |
| `frontend/src/routes/api/voice/[action]/+server.ts` | `telnyx-sms` dans `PUBLIC_ACTIONS`, forwarding des en-têtes Telnyx |
| `docs/telephony-landscape.md` | cartographie complète + résultat |
| `docs/number-port-out-runbook.md` | résultat en tête (port-out/US Mobile devenus inutiles) |
| `docs/voice-relay-runbook.md` | §5.7 statut live Telnyx |

Commits : `257749f` (adaptateur + Worker), `4cbf034` (docs résultat).

## 4. Pièges et leçons (à ne pas réoublier)

### Telnyx — niveaux de compte
- **Pretrial** : 1 numéro US à vie, **SMS entrants limités au numéro vérifié**, numéro repris à 30 j, pas de clé publique.
- **Trial** : vérification d'identité (GitHub/LinkedIn/Onfido), crédit 5 $, **entrant toujours limité au numéro vérifié**.
- **Paid** (ce qu'on a) : 2FA + numéro de téléphone vérifié + adresse de service + carte + paiement effectué → SMS entrants normaux.
- **Verified** : KYC + éval AI agent (non nécessaire ici).
- **Pays d'origine** : c'est l'adresse de service qui le détermine. Adresse US (ami) → pays US
  → numéros US achetables en Paid. Adresse FR → numéros FR uniquement en Paid.
- Les numéros US achetés sur Telnyx n'ont pas tous le même libellé opérateur au lookup :
  `Telnyx - Windstream - SVR`, `Telnyx - Telnyx - SVR`, `Telnyx/1 A2P - SVR`, **`Telnyx LLC`**.

### Tinder — contrôle opérateur
- **REFUSE** `+13024397036` (302) libellé `Telnyx - Windstream - SVR` :
  « Your phone carrier isn't supported. Try a new number. » (numéro supprimé).
- **ACCEPTE** `+14129391569` (412) libellé `Telnyx LLC` → SMS envoyé, OTP complet reçu.
- Twilio `+18787788940` était aussi accepté par Tinder (libellé `Twilio - SMS/MMS-SVR`)
  mais Twilio caviarde l'OTP (`30038`) même en compte Full.
- Méthode : vérifier un numéro candidat avec **Twilio Lookup** (`line_type_intelligence`)
  avant achat, privilégier le libellé `Telnyx LLC`. Test réel obligatoire in fine.

### Limites connues
- **Telegram bloque les OTP vers les numéros VoIP** : le 2027-01-02, Telegram
  (shortcode `85474`) a répondu sur `+14129391569` par un SMS de blocage
  (« This message was blocked. Verification codes from messaging platforms are
  not supported on VoIP numbers due to fraud prevention. ») — aucun code émis.
  Même famille de blocage possible pour WhatsApp/banques. Solution : un vrai
  numéro mobile (SIM US Mobile / eSIM mobile réelle), pas un CPaaS.
- Pas de SMS entrants **internationaux** sur ce numéro (`international_inbound: false`) :
  un SMS depuis un +33 ne sera pas reçu ; les sources US (shortcodes, agrégateurs) passent.
- **Sortant** : non testé/non configuré (trafic `A2P` ; l'envoi US longue durée nécessiterait
  probablement une campagne 10DLC). Non nécessaire au besoin OTP.
- Auto-SMS Telnyx→Telnyx interdit (`40310`). Twilio→Telnyx échoue en `30034` (10DLC Twilio).
- Certains services refusent encore les numéros VoIP/CPaaS (voir wiki Soprani/JMP) ;
  au cas par cas. Tinder est validé.

## 5. Maintenance / exploitation

- **Garder du crédit et un moyen de paiement** sur le compte Telnyx (le numéro est facturé
  ~1,10 $/mois ; le supprimer si on ne paie plus).
- **Ne pas supprimer** le messaging profile `gafam-sms` ni le webhook.
- **Ajouter un numéro** : `POST /v2/number_orders` avec `messaging_profile_id` ;
  vérifier le libellé lookup avant ; tester sur le service cible.
- **Libérer un numéro** : `DELETE /v2/phone_numbers/{id}` (irréversible).
- **Rotation clé publique** : Mission Control → Keys & Credentials → Public Key →
  `GET /v2/public_key` → mettre à jour `TELNYX_PUBLIC_KEY` (VPC + local) → recréer `gafam-api`.
- **Redéployer le VPC** : utiliser `recreate-gafam-api.sh` (préserve `JWT_SECRET`/Watchtower).
- **Surveillance** : `GET /v2/balance` ; logs `docker logs gafam-api | grep -i telnyx` ;
  table `sqlite3 /root/gafam_data/gafam_relay.sqlite 'SELECT * FROM gafam_twilio_sms ORDER BY id DESC LIMIT 10;'`.
- **Voir les SMS** : onglet Voice de `gafam.cloud` (requête `GET /api/web/voice/twilio-sms`,
  session). Les messages Telnyx y apparaissent mélangés aux SMS Twilio.

## 6. Actions optionnelles (non bloquantes)

- **US Mobile** : commande 7,49 $ du 27/12 (kit Dark Star, expédition 4 jan) devenue inutile
  pour l'OTP → annuler/rembourser si possible, sinon laisser tomber.
- **Twilio** : `+18787788940` reste actif pour le dialer voix (ou à porter plus tard vers Telnyx) ;
  ne pas l'utiliser pour l'OTP (filtre 30038).
- **Voix Telnyx** : le numéro `+14129391569` supporte la voix ; il manque une connexion
  (TeXML app / SIP connection) pour l'utiliser en appels entrants/sortants. À faire si on veut
  remplacer Twilio Voice.
- **UI OTP** : l'onglet Voice affiche les SMS bruts ; on peut ajouter l'extraction du code
  (`detectSmsCodes`) + un endpoint « dernier OTP » pour les agents/browser automation.
- **9eSIM / Silent.link** et **Crypton / Hologram / JMP** restent documentés dans
  `docs/telephony-landscape.md` comme alternatives (numéros réels mobiles, zéro KYC, etc.)
  si un service exige un vrai numéro mobile non-CPaaS.
