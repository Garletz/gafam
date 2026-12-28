# Paysage téléphonie — numéro US (ou autre) libre, hébergeable, recevant les OTP

> recherche du 2026-12-27, sources officielles vérifiées le jour même (URLs en fin de doc).
> Objectif : trouver un numéro qui reçoit les **OTP/SMS intacts**, utilisable depuis la France,
> utilisable sur le VPC / en cloud, sans exposer le `0628782725`, avec le moins de contraintes
> possible (KYC, pays, matériel).

## 0. Résultat (mise à jour 2026-12-28) — Telnyx validé ✅

- Compte Telnyx : Pretrial → vérification GitHub → Trial ($5) → **Paid** (adresse US
  de l'ami à Wilmington + TOTP + carte + ~10 $ de crédit) a débloqué les numéros US.
- **Piège Tinder découvert** : le contrôle opérateur de Tinder rejette certains
  libellés Telnyx. `+13024397036` (302, lookup `Telnyx - Windstream - SVR`) →
  **« Your phone carrier isn't supported »**. `+14129391569` (412, lookup
  `Telnyx LLC`) → **accepté**. Tinder a envoyé le code, reçu **complet** par le
  webhook Telnyx (`message.received` → Ed25519 → `gafam_twilio_sms` :
  `Your Tinder code is 490691 …`) et le numéro est **vérifié dans Tinder**.
- Numéro actif : **`+14129391569`** (id `3124996345190942098`), messaging profile
  `4001a2bd-6207-4086-8f9c-5c1a9cec329b`, webhook
  `https://gafam.cloud/api/voice/telnyx-sms`. Le numéro 302 rejeté a été libéré.
- Le port-out du `+18787788940` et US Mobile ne sont plus nécessaires pour l'OTP
  Tinder (le `+18787788940` reste chez Twilio pour la voix, avec le filtre 30038).

## 0bis. Résumé exécutif (analyse initiale)

| Rang | Option | Nature | Coût | Verdict |
|---|---|---|---|---|
| **1** | **Telnyx** (CPaaS, webhook) | Numéro cloud VoIP, API | **1 $/mois** + ~0,007 $/SMS entrant | **À tester d'abord (~1 $)**. Aucun filtre OTP documenté, webhook texte intégral, port-in possible. Risque : Tinder pourrait classer VoIP (mais il a accepté le numéro Twilio → encourageant). |
| **2** | **Silent.link US.PLUS** + carte **9eSIM** | **Vraie eSIM mobile US** en roaming France | **~98 $/an** + 15–24 $ carte | Vrai numéro mobile +1, zéro KYC, paiement crypto, roaming 160+ pays. SMS entrants seulement. Fiabilité SMS « parfois capricieuse » (aveu FAQ). À garder si Tinder refuse le VoIP. |
| **3** | **US Mobile + ami US** (déjà payé 7,49 $) | Vraie SIM US (AT&T) | forfait + add-on roaming 15 $ | Vrai mobile US, mais **provisioning US obligatoire par l'ami** + forfait payant (le trial n'a pas le roaming). Plan déjà lancé. |
| **4** | **Crypton.sh SIM physique hébergée** | Vraie SIM MNO hébergée par un tiers, API/inbox chiffrée | **14 €/mois** (UK) | « SIM dans le cloud » sans matériel. **Pas de numéro US** (UK/DE/PL/CH). Short-term 1–6 mois, UK en stock. Long-term (Android dédié) sur liste d'attente. |
| **5** | **Hologram** (SIM IoT + modem) | SIM IoT mondiale, API | 1 $/mois + 3 $ SIM + 0,03 $/Mo | SMS entrants gratuits, n° non-géographique fourni ; **alias US payant** (adresse de facturation US requise) ; **nécessite un modem/téléphone** pour recevoir (pas d'inbox cloud seule). |
| **6** | **JMP.chat** | Numéro US/CA via XMPP (VoIP) | 4,99 $/mois | Cloud pur, sans SIM, sans matériel. VoIP → acceptation variable selon les services (voir wiki Soprani). |
| — | Twilio | — | — | **Éliminé** : caviarde les OTP entrants (30038) même en compte Full (vérifié via API). |
| — | Plivo | — | — | **Éliminé** : SMS réservé au plan Enterprise (≥ 1 000 $/mois). |
| — | Numéros virtuels Crypton | Cloud VoIP | 5 €/mois | **Éliminé pour Tinder** : « app 2FA not supported » (leur propre FAQ). |
| — | Google Voice / TextNow / Hushed / MySudo / Burner | VoIP app | 0–5 $/mois | Non programmables/hébergeables, souvent rejetés (VoIP), pas de garantie OTP. |

## 1. Ce dont le projet a besoin (état réel)

- Numéro cible actuel : `+18787788940` (Twilio, compte Full, PIN/CSR de port-out déjà obtenus).
- Pipeline SMS déjà en place côté VPC :
  - `POST /api/voice/sms-forward` (Twilio) → table `gafam_twilio_sms`
  - lecture session : `GET /api/web/voice/twilio-sms`
  - extraction OTP : `vpc-relay/sms_codes.go`
  - second chemin : APK GAFAM sur Honor X8 5G (slot 2) → `gafam_sms` / codes sur `gafam.cloud`.
- Exigences dures : OTP **complets** (pas de caviardage), utilisable depuis la France,
  ne jamais exposer le `0628782725`, coût raisonnable, secrets hors commits.
- Souhaits : numéro US de préférence (ou autre pays « libre »), hébergeable sur le VPC ou
  service externe, sans dépendre d'un ami ni d'un déplacement aux US si possible, KYC minimal.

## 2. Les trois vérités techniques qui filtrent l'essentiel

1. **Un VPC n'a pas de radio.** On ne peut pas « héberger une SIM » sur un serveur sans matériel
   radio (modem LTE USB, téléphone Android, boîtier GSM). Sur le VPC on peut héberger un **PBX**
   (Asterisk/FreeSWITCH) et des **webhooks**, mais le numéro appartient toujours à un opérateur /
   fournisseur en amont. Une « SIM hébergée » implique donc soit un tiers qui possède le matériel
   (Crypton), soit un modem/téléphone chez soi (Honor + APK GAFAM, chan_quectel…), soit une eSIM
   dans un téléphone.
2. **Type de numéro : mobile réel vs VoIP.** Les services interrogent des bases de lookup
   (carrier, type de ligne : mobile / fixe / VoIP). Beaucoup refusent les VoIP/non-fixed VoIP pour
   l'inscription/2FA (ChatGPT, WhatsApp, banques…). Un « numéro virtuel cloud » est presque toujours
   tagué VoIP. Un numéro issu d'une SIM MNO (vraie carte mobile, y compris eSIM d'un opérateur
   mobile) est tagué mobile.
   - **Nuance vérifiée sur notre cas** : Twilio est VoIP et **Tinder a bien envoyé ses SMS** au
     `+18787788940` (ce sont les logs Twilio 30038 qui montrent que le message est arrivé puis a été
     caviardé par Twilio). Donc Tinder n'a pas rejeté le VoIP ; d'autres services le feront.
3. **Filtrage OTP côté fournisseur.** Twilio caviarde les OTP entrants (`30038`) **même sur compte
   Full** (vérifié via l'API le 2026-12-27 : compte `type=Full` depuis le 7 déc ; messages Tinder des
   17–18 déc `status=failed`, `error_code=30038`, corps `**Your Tinder code is**`). Ce n'est pas un
   réglage. Crypton dit explicitement que ses numéros virtuels ne supportent pas la 2FA d'apps.
   Telnyx, à l'inverse, documente que la redaction de texte est **opt-in** (par défaut désactivée) et
   livre le texte intégral des SMS entrants par webhook — aucun filtre OTP documenté.
   **Asterisk/SIP ne change ni le type de numéro ni le filtre du fournisseur** : le PBX ne fait que
   recevoir le flux du trunk.

## 3. Cartographie des architectures

### A. Numéro CPaaS programmable (100 % cloud, webhook/API)

| Fournisseur | Numéro US | SMS entrant | Filtre OTP | Prix | Port-in | Remarques |
|---|---|---|---|---|---|---|
| **Telnyx** | oui | webhook `message.received`, texte intégral, `redaction_enabled=false` par défaut | aucun documenté | **1 $/mois** + 0,004 $/SMS + frais opérateur (~0,0025–0,0045 $) | API porting (LOA, PIN/passcode, FastPort US possible le jour même) | Compte self-serve, carte bancaire. Messaging profile + webhook requis. **Meilleur candidat.** |
| DIDWW | oui + 90 pays | tronc SMS entrant (e-mail / HTTP / SMPP) | non documenté | sur devis / entreprise | portabilité mondiale gratuite | Très large couverture pays (numéros mobiles/locaux/toll-free), orienté conformité/entreprise. |
| Twilio | oui | webhook | **OUI : 30038 (même Full)** | — | — | Éliminé pour l'OTP entrant. |
| Plivo | oui | webhook | — | — | — | **SMS uniquement en plan Enterprise (≥ 1 000 $/mois)** → éliminé. |
| Vonage / Bandwidth / Sinch | oui | webhook | non vérifié | variable (souvent plus cher, self-serve inégal) | oui | Alternatives de repli si Telnyx échoue. |

`+` avantages : aucun matériel, webhook direct vers le VPC, coût ~1 $/mois, numéro porté
(le `+18787788940` reste le même), extensible (voix/SIP, plusieurs pays).
`−` limites : numéro classé VoIP (accepté par Tinder dans notre cas Twilio, pas garanti pour
tous les services), KYC léger (compte + moyen de paiement).

### B. eSIM mobile réelle nomade (vrai numéro mobile, sans opérateur local)

| Service | Numéro | Type | Prix | KYC / paiement | Notes |
|---|---|---|---|---|---|
| **Silent.link US.PLUS** | **US +1** (entrant seulement) | eSIM d'un opérateur mobile avec **roaming 160+ pays** | **93 $ + 5 $ solde initial ≈ 98 $/an** (bail du numéro 1 an) | **zéro KYC, aucun e-mail** ; BTC/Lightning/XMR/USDT | Data ~1,60 $/Go aux US, 0,83 $/Go Europe. FAQ : « real, legit mobile number » ; SMS entrants seulement (pas de SMS sortant) ; **réception SMS parfois capricieuse au changement de réseau** (contournement : forcer le réseau/3G). |
| 9eSIM (carte physique programmable) | — | eUICC dans le slot 2 du Honor | 15 $ (V0) / 20 $ / 24 $ / 29 $ | carte bancaire | Nécessaire car le Honor X8 5G n'a pas d'eUICC. App Android 10+ + contrôle de compatibilité. |
| Crypton Line (eSIM vraie ligne) | FR +33 (50 €/30 j), UA +380 (20 €), UK +44 (120 €/365 j) | eSIM opérateur, appels+SMS | voir prix | pas de KYC, carte/crypto | **Pas de numéro US.** « Banks, WhatsApp and iMessage may still refuse the number ». |

`+` seul chemin « vrai mobile » sans ami US ni déplacement : le numéro US (ou UK) arrive en
roaming France. Zéro KYC, paiement crypto.
`−` eSIM seule → nécessite 9eSIM (Honor) ou un second téléphone compatible eSIM ; bail annuel
payé d'avance ; fiabilité SMS signalée comme irrégulière par l'éditeur ; pas de port-in du
`+18787788940` documenté ; numéro « lease » (renouvellement annuel).

### C. SIM physique hébergée par un tiers (« SIM dans le cloud »)

| Service | Pays / stock | Prix | Notes |
|---|---|---|---|
| **Crypton.sh short-term** | UK (10+), DE (1), PL (10+), CH (1) — **pas US** | **14 €/mois UK**, 23 € CH, 28 € DE/PL | SIM physique réelle dans leur gateway partagé ; 1–6 mois ; SMS entrants via inbox chiffrée + **API** ; « may work for some verification, not guaranteed ». |
| **Crypton.sh long-term** | sur liste d'attente (stock à venir) | sur devis / bundle 3–12 mois | SIM dans un **Android dédié** (gateway Shadow), 3–12 mois prépayés, SMS émis avec ton numéro, présenté comme « best option for 2FA ». |
| Crypton.sh virtuel | US 5 €/mois, CA 5 €, NL 12 € | — | **Ne supporte pas la 2FA d'apps** (« Banks, WhatsApp, Telegram, and app 2FA are not supported ») → inutilisable pour Tinder. |
| Crypton BYOD / self-host | avec ton propre Android + SIM | plateforme Docker | Pattern « auto-hébergé » : ton téléphone + SIM reliés à leur plateforme. |

`+` vraie SIM MNO, gestion 100 % en ligne (inbox + API), pas de matériel chez soi, pas de KYC.
`−` pas de numéro US ; le short-term passe par une gateway partagée (vérification « pas garantie ») ;
le long-term est en attente ; opérateur récent (postmortem juin 2025 : serveur saisi en Islande,
52 h d'arrêt, aucune donnée compromise ; canari juridique publié).

### D. SIM IoT / « cloud SIM » + modem

**Hologram** : SIM IoT mondiale (190+ pays, roaming), **MSISDN non-géographique** fourni pour les
SMS entrants ; possibilité d'acheter un **numéro localisé (US) comme alias** de réception (adresse
de facturation du pays requise — possible via l'adresse de l'ami US ; frais mensuels), pas de voice.
Prix : **1 $/mois/SIM + 3 $ la carte + 0,03 $/Mo** ; **SMS entrant gratuit**, sortant 0,19 $.
**Mais** la réception d'un SMS tiers nécessite que la SIM soit **enregistrée sur un réseau dans un
modem/téléphone** (ex. `mmcli` sur Linux, ou Honor + APK GAFAM) ; l'API cloud sert à envoyer vers la
SIM et à lire les réponses/logs. Ce n'est pas une inbox SMS sans matériel.
`+` carte SIM physique facile à insérer dans le Honor (slot 2), roaming France, coût faible.
`−` matériel nécessaire, numéro non-géographique par défaut (à éviter pour les services), alias US
payant + adresse US, pas de port-in du numéro existant, orienté IoT.

### E. Opérateur classique / MVNO (vraie SIM, contraintes locales)

- **US Mobile (déjà commandé, 7,49 $)** : SIM physique US (Dark Star/AT&T) livrée chez l'ami US.
  Doc officielle : WiFi Calling nécessite d'être aux US ; roaming natif nécessite un **usage
  domestique US préalable** et s'active **uniquement connecté à un réseau US** ; le **trial n'inclut
  pas le roaming** → forfait payant (Starter annuel avec roaming inclus, ou add-on 15 $ :
  1 Go/150 min/150 SMS). Donc l'ami doit activer/provisionner aux US avant réexpédition.
- **Giffgaff / MVNO UK, eSIM US activables de l'étranger** : la règle générale des MVNO est
  l'activation depuis leur pays ou une présence réseau locale ; rien de vérifié qui permette une
  activation 100 % France sans matériel/roaming. Les services nomades (Silent.link, Crypton Line)
  sont l'exception.

### F. Self-host VoIP sur le VPC (Asterisk / FreeSWITCH) et GSM gateway

- **Asterisk/FreeSWITCH sur le VPC** : c'est un PBX. Il ne fournit **pas** de numéro : il faut un
  trunk SIP/DID chez un fournisseur (Telnyx, DIDWW, etc.) — donc on retombe sur le type de numéro et
  la politique OTP du fournisseur. Les SMS arrivent en pratique par **webhook HTTP** (Telnyx, DIDWW,
  Crypton…), rarement par SIP MESSAGE ; Asterisk n'apporte rien pour l'OTP par SMS et ajoute une
  surface d'attaque (SIP, RTP). Le VPC a **1 vCPU, ~961 Mo de RAM (433 Mo dispo), 4,9 Go disque
  libre** : Asterisk tournerait (petit), mais sans bénéfice ici. Utile seulement si on veut un jour
  l'IVR/voix SIP hors SDK navigateur.
- **GSM gateway / modem LTE + SIM (vrai self-host)** : là on héberge réellement la ligne chez soi :
  modem USB LTE (`chan_quectel` sur Asterisk) ou téléphone Android avec la SIM + script qui relaie
  les SMS. **C'est déjà le rôle du Honor + APK GAFAM** ; le VPC reçoit par Internet. La SIM doit
  venir d'un opérateur qui roam en France (US Mobile payant, Silent.link, Hologram, Crypton UK en
  itinérance EU…).
- **Crypton BYOD self-host** : pattern équivalent (Android + SIM branchés à une plateforme
  auto-hébergée en Docker).

### G. Écartés et pourquoi

- **Twilio** : 30038 sur compte Full → impasse pour l'OTP entrant.
- **Plivo** : SMS enterprise uniquement (≥ 1 000 $/mois).
- **Numéros virtuels Crypton** : 2FA d'apps explicitement non supportée.
- **Google Voice, TextNow, Hushed, MySudo, Burner, Sonetel/Localphone (VoIP)** : numéros VoIP,
  souvent rejetés ou filtrés ; pas d'API webhook orientée hébergement ; peu fiables pour les OTP.
- **Services « SMS verification » jetables** (sms-activate, 5sim, juicysms, buynumber.io, SMSPool,
  etc.) : location d'un numéro pour un code unique, pas une ligne durable ; politiquement à la
  limite des CGU des services ; à réserver aux tests, pas à la ligne Tinder.
- **Clonage/spoof SIM, faux KYC** : exclus (règles du projet + illégal).

## 4. Tableau comparatif maître

| Option | Numéro « réel mobile » ? | OTP Tinder plausible ? | Hébergeable/cloud ? | Sans matériel ? | Sans ami US ? | KYC | Coût |
|---|---|---|---|---|---|---|---|
| Telnyx (US) | non (VoIP) | **oui (test 1 $)** | oui (webhook → VPC) | oui | oui | léger (carte) | ~1 $/mois |
| Silent.link US.PLUS | **oui** | oui (probable) | non (eSIM dans téléphone/9eSIM) | non (9eSIM 15–24 $) | oui | **aucun** (crypto) | ~98 $/an |
| US Mobile + ami | **oui** | oui | non (SIM dans téléphone) | non | **non** | léger | forfait + 15 $ |
| Crypton SIM UK | **oui** | oui (à confirmer) | oui (SIM chez eux, API) | oui | oui | aucun | 14 €/mois |
| Hologram IoT | oui (MSISDN IoT) | incertain | oui (modem à la maison) | non | oui | compte | ~1 $/mois + conso |
| JMP.chat | non (VoIP) | variable | oui (XMPP) | oui | oui | léger | 4,99 $/mois |
| Crypton virtuel | non (VoIP) | **non (2FA refusée)** | oui | oui | oui | aucun | 5 €/mois |

## 5. Recommandation et plan de test

**Principe : tester le moins cher d'abord, ne porter le `+18787788940` qu'après preuve.**

1. **Phase 0 — US Mobile (avant le 4 jan, expédition).** Décider : annuler/rembourser le kit
   (7,49 $, policy défavorable mais non expédié) si on ne veut pas dépendre de l'ami ; ou le garder
   comme plan de secours « vrai mobile US » (puis forfait payant + provisioning ami).
2. **Phase 1 — Test Telnyx (~1 $).**
   - Créer le compte Telnyx (carte saisie par l'utilisateur).
   - Acheter **un** numéro US (~1 $), créer un messaging profile et pointer son webhook vers le VPC
     (`https://gafam.cloud/api/voice/telnyx-sms` ou équivalent).
   - Coder l'adaptateur Telnyx dans `vpc-relay` : vérification ed25519 des webhooks, événement
     `message.received`, insertion dans `gafam_twilio_sms` (même pipeline dashboard/OTP).
   - Demander un code Tinder sur ce numéro **avant de porter** quoi que ce soit.
   - **Critère de succès** : le code arrive **en entier** sur `gafam.cloud`.
3. **Phase 2 — Port du `+18787788940` Twilio → Telnyx (si phase 1 OK).**
   - Garder Twilio actif jusqu'au port terminé ; `emergency_status` → `Inactive` après dépôt.
   - Infos port déjà prêtes (PIN/CSR/account dans `.env.voice`, ticket 30734501). Telnyx exige la
     LOA + facture/preuve de facturation ; FastPort US possible le jour même.
   - Vérifier à nouveau Tinder OTP sur le numéro porté.
4. **Phase 3 — Replis si Tinder refuse Telnyx / le VoIP.**
   - **Silent.link US.PLUS + 9eSIM** (~113 $ première année) : vrai mobile US en roaming France.
     Attention fiabilité SMS (contourner en changeant de réseau si besoin).
   - **Crypton UK SIM 14 €/mois** si un vrai numéro UK hébergé suffit (pas US).
   - **US Mobile + ami** si le vrai mobile US est indispensable et que l'ami coopère.
5. **Asterisk sur le VPC** : non requis pour ce besoin ; à garder en tête uniquement pour une future
   voix 100 % SIP (le VPC est très juste en RAM/disque).

## 6. Ce qui peut être codé immédiatement (côté VPC)

- `POST /api/voice/telnyx-sms` : vérification de signature `telnyx-signature-ed25519` +
  `telnyx-timestamp`, filtre `data.event_type == "message.received"`, extraction
  `payload.from.phone_number`, `payload.text`, `payload.id` ; insertion dédupliquée dans
  `gafam_twilio_sms` → la route session `GET /api/web/voice/twilio-sms` et le dashboard existants
  affichent déjà le numéro.
- Variables d'env : `TELNYX_PUBLIC_KEY` (signature), URL de base du webhook.
- Tests unitaires (signature valide/invalide, payload, dedup) + mise à jour runbooks.
- Optionnel : route générique `POST /api/voice/sms-hook` avec adaptateur par fournisseur.

## 7. Sources vérifiées (2026-12-27)

- API Twilio : `/2010-04-01/Accounts/{sid}.json` (`type=Full`, `date_updated=2026-12-07`) ;
  `/Messages.json` (erreurs `30038` des 17–18 déc 2026).
- Twilio 30038 : https://www.twilio.com/docs/api/errors/30038
- Telnyx pricing : https://telnyx.com/pricing/messaging ; https://telnyx.com/pricing/numbers
- Telnyx webhooks entrants : https://developers.telnyx.com/docs/messaging/messages/receiving-webhooks
- Telnyx messaging profiles (redaction opt-in) : https://developers.telnyx.com/api-reference/profiles/create-a-messaging-profile
- Telnyx porting : https://developers.telnyx.com/docs/numbers/porting/getting-started
- Plivo pricing (SMS enterprise) : https://www.plivo.com/pricing/
- Silent.link : https://silent.link/ , /faq , /rates ; prix stock public `POST https://silent.link/api/v1/stock`
- 9eSIM : https://www.9esim.com/
- Crypton.sh : https://crypton.sh/numbers/virtual , /numbers/short , /numbers/long , /line , /faq ;
  blog « Physical SIM vs VoIP » (2026-10-14), postmortem (2025-11-20), « New SMS Content Filter » (2026-01-17)
- Hologram : https://hologram.io/pricing/ ; docs SMS entrants : https://docs.hologram.io/guides/communication/purchase-a-phone-number-to-send-sms-messages-to-a-sim ; https://docs.hologram.io/guides/rest-api/send-and-receive-sms-using-the-rest-api
- DIDWW : https://www.didww.com/ ; API https://doc.didww.com/api3/2026-11-19/index.html
- JMP.chat : https://jmp.chat/ , /faq ; blog SMS Account Verification : https://blog.jmp.chat/b/2022-sms-account-verification ; wiki acceptation : https://wiki.soprani.ca/FAQ/Why%20isn%27t%20my%20number%20being%20accepted%20by%20an%20online%20service%3F
- US Mobile (contraintes roaming/WiFi Calling) : docs officielles, cf. `docs/number-port-out-runbook.md`.
