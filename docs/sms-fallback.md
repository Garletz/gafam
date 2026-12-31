# SMS fallback cloud (téléphone éteint) — design & exploitation

> Ajouté le 2026-12-31. Objectif : depuis le web (ou un agent), envoyer un SMS
> même quand le Honor/APK est complètement éteint, via le numéro Twilio
> `+18787788940` ; quand le téléphone se rallume, la conversation est déjà
> cohérente côté VPC et les messages cloud sont recopiés dans l'app SMS native.

## 1. Modes d'envoi (sélecteur dans le composer web)

| Mode | Comportement |
|---|---|
| **Auto** (défaut) | APK en ligne (vu < 45 s) → file outbox, envoi par la SIM (`via='sim'`). APK hors ligne → envoi immédiat via Twilio (`via='cloud'`). |
| **SIM** | Toujours mis en file pour l'APK (part au rallumage si hors ligne). Jamais de cloud. |
| **Cloud** | Toujours via Twilio, même si le téléphone est en ligne. Erreur si Twilio échoue. |

L'indicateur au-dessus du champ de saisie affiche l'état réel (point vert =
SIM en ligne, bleu = Twilio cloud, rouge = hors ligne/file) et le numéro
expéditeur cloud. Le choix est mémorisé dans `localStorage` (`gafam_sms_mode`).

**Expéditeur visible** : Twilio/Telnyx ne peuvent pas envoyer un SMS avec
`From = +33628782725` sans héberger/porter le 06 chez eux. En mode cloud le
destinataire voit le numéro US `+18787788940` (souvent réécrit en shortcode par
les opérateurs français) ; les réponses reviennent quand même au VPC.
Les urgences et numéros courts ne partent **jamais** par le cloud.

## 2. Flux

```
Composer web → POST /api/web/sms/outbox {recipient, body, mode} (chiffré session)
   │  mode=cloud  ou  (mode=auto & APK hors ligne) → Twilio REST Messages.json
   │      From=+18787788940  StatusCallback=/api/voice/twilio-sms-status
   │      → gafam_sms status='sent', via='cloud', cloud_sid=SM...
   │  sinon → gafam_outbox (route=auto|sim) → APK (poll 1 s) → SIM
   ▼
Dispatcher VPC (goroutine 5 s) : si APK hors ligne depuis >45 s, prend les
lignes outbox route<>'sim' vieilles de >5 s et les envoie via Twilio ;
échec → requeue pour l'APK (cooldown 5 min).
```

Réponses : Twilio webhook `/api/voice/sms-forward` → stocke dans
`gafam_twilio_sms` **et** dans `gafam_sms` (`status='inbox'`, `via='cloud'`) →
la réponse apparaît dans la conversation du contact. Le forward TwiML legacy
vers le 06 est désactivé par défaut (`SMS_TWIML_FORWARD=0`).

## 3. Synchro au rallumage (APK)

- `GET /api/auth/sms/cloud-sync?since=<id>` (auth APK, chiffré AES-GCM) renvoie
  les lignes `gafam_sms` `via='cloud'` (`sent` → type 2, `inbox` → type 1).
- L'APK (`RelayForegroundService.syncCloudMessages`, toutes les 5 s) les insère
  dans `content://sms` (même timestamp → la dédup VPC `sender+body+timestamp`
  évite tout doublon quand `SmsHistorySync` renvoie l'historique au VPC).
- Un message parti par le cloud est supprimé de `gafam_outbox` → l'APK ne le
  renvoie pas au rallumage.

## 4. Schéma SQLite (migrations idempotentes)

- `gafam_sms` : `via` (`''`/`sim`/`cloud`), `cloud_sid`, `delivery_status`.
- `gafam_outbox` : `route` (`auto`/`sim`).

## 5. Variables d'environnement (`.env.voice` + `/root/.env.voice`)

```env
SMS_FALLBACK=on|off                 # on par défaut si creds Twilio présents
SMS_CLOUD_FROM=+18787788940         # numéro Twilio expéditeur du fallback
TWILIO_SMS_STATUS_URL=https://gafam.cloud/api/voice/twilio-sms-status
SMS_TWIML_FORWARD=0                 # 1 = ancien forward TwiML vers le 06
# + TWILIO_ACCOUNT_SID / TWILIO_AUTH_TOKEN (déjà présents)
```

## 6. Endpoints ajoutés

| Route | Auth | Rôle |
|---|---|---|
| `GET /api/web/sms/config` | session | état APK/cloud pour le composer |
| `POST /api/web/sms/outbox` | session | accepte `mode` (auto/sim/cloud) |
| `POST /api/voice/twilio-sms-status` | signature Twilio | delivery status cloud |
| `GET /api/auth/sms/cloud-sync` | APK | miroir cloud → téléphone |
| `POST /api/voice/sms-forward` | signature Twilio | réponses → conversation |

Proxy frontend : `GET /api/proxy/sms-config`. Worker : `twilio-sms-status`
ajouté aux actions webhook publiques (`/api/voice/[action]`).

## 7. Coût / limites

- Cloud = uniquement quand le téléphone est hors ligne (ou mode Cloud forcé) ;
  tarif Twilio international (~quelques centimes/SMS). Téléphone en ligne = SIM.
- Twilio peut envoyer vers la France (test `delivered` du 2026-12-18). Telnyx
  `+14129391569` ne peut pas envoyer vers la France sans alpha sender (40306)
  et reste dédié à l'OTP entrant US.
- Échec Twilio en mode Auto → le message reste en file et part par la SIM au
  rallumage.
