# KoraFlow MVP

**The MVP is a working web app in Go:** `koraflow/`. Every tester opens the game link on their own phone.
Live link: add the Railway address here once it is generated.

## What it does
- Organizer creates a game (venue, pitch price, kick-off, reply deadline, format) and shares it to WhatsApp, with a preview card.
- Players open the link, type a name (no sign-up) and tap **I'm in**, **Maybe** or **Can't play**. Maybes are released at the deadline.
- **Pay to lock (manual):** each player sends one fixed share by BenefitPay and taps "I've sent it"; the organizer confirms, and the spot locks. KoraFlow never handles money. The organizer can switch pay-to-lock off for a reliable group.
- **Waitlist:** when the game is full, new players wait. If someone drops out, the first person waiting moves up, and a paid drop-out is listed for a refund once the replacement pays.
- **Re-plan** a short game to a smaller format, or cancel and list everyone to refund.
- **Balanced teams** by level. The organizer can set a player's real level; self-rated players are split evenly between the teams.
- **Venue view:** prepaid bookings KoraFlow brought, drop-outs refilled, and the 3% to 5% commission (free trial on by default).

## Files
- `koraflow/`: the app (Go). How to run and deploy: `koraflow/README.md`
- `app/index.html`: the first single-file prototype (kept for reference; data stayed on one phone)
- `KoraFlow_MVP_Plan_and_User_Testing.docx`: MVP workbook answers, test plan, and the record sheet for 5 real users
- `Evidence/App_Screens/`: screenshots of the Go app with demo players
- `Evidence/Prototype_Screens/`: screenshots of the earlier single-file prototype
- `Evidence/User_Tests/`: real test evidence (photos, screenshots, notes, with consent)

## Changes made from evidence
- Live cost per head removed: Organizer 1 said groups split the price equally. Each player sees one fixed share.
- Pay-to-lock can be switched off, and the payment step states the refund guarantee: Organizer 1 warned some players may not want to pay in advance.
- Moved from one shared phone to a real link on each player's phone, so the test matches real use in a WhatsApp group.
- Organizer-verified levels, because strangers who join a group often overrate themselves.
