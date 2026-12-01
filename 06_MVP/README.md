# KoraFlow MVP

**New: real multi-phone app in Go** in `koraflow/` (each tester uses their own phone; see `koraflow/README.md`). The single-file prototype below is kept for reference.

A working web app in one file: `app/index.html`. Open it in any phone or laptop browser. Nothing to install.

**Working link (after GitHub Pages is switched on):** `https://haymarhoon10-ops.github.io/7012Project/06_MVP/app/`
To switch it on: repository Settings → Pages → Source "Deploy from a branch" → `main`, folder `/ (root)`.

## What it does
- Organizer creates a game (venue, pitch price, kick-off, reply deadline, format) and shares the link to WhatsApp.
- Players tap **I'm in** or **Maybe**. Maybes are released at the deadline.
- **Pay to lock:** a player pays a fixed share (pitch price ÷ squad size) to hold a spot. The organizer can switch this off for a reliable group.
- **Waitlist:** when the game is full, new players wait. If a player drops out, the first on the waitlist moves up, and the drop-out is refunded once the replacement pays.
- When every spot is paid, the booking is **confirmed and prepaid** to the venue.
- **Re-plan** a short game to a smaller format, or cancel and refund everyone.
- **Balanced teams** from each player's self-rated skill.
- **Venue view:** prepaid bookings KoraFlow brought, drop-outs refilled, and the 3% to 5% commission (free trial on by default).

## What is manual or simulated (for the test only)
- Payments are simulated with a BenefitPay-style screen. No money moves.
- Data stays in the browser. In a test, each "player" takes a turn on the same phone using the **Player view** picker.
- **Test controls** add demo friends or jump to the reply deadline.

## Files
- `app/index.html`: the app
- `KoraFlow_MVP_Plan_and_User_Testing.pdf`: MVP workbook answers, test plan, and the record sheet for 5 real users (editable Word version next to it)
- `Evidence/Prototype_Screens/`: screenshots of the main journey
- `Evidence/User_Tests/`: add real test evidence here (photos, screenshots, notes, with consent)

## Changes made from the organizer interviews
- Live cost per head removed: Organizer 1 said groups split the price equally. Each player now sees one fixed share.
- Pay-to-lock can be switched off, and the payment screen states the refund guarantee: Organizer 1 warned that some players may not want to pay in advance.
