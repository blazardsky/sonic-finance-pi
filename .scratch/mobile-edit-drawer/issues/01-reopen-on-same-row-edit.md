# Re-editing the same row reopens the mobile form drawer

Status: ready-for-agent

## Behaviour

On a phone, every tap on a row's "Modifica" action opens the form drawer showing that row, including when it is the same row that was last being edited.

Today the drawer opens only when the edited row *changes*. Steps that fail:

1. Mobile width, Spese. Azioni → "Modifica spesa" on row A: the drawer opens.
2. Close the drawer with its X ("Nascondi modulo").
3. Azioni → "Modifica spesa" on row A again: the drawer stays closed and only the + button reopens it.

Closing with X must keep its current meaning: the edit stays loaded, and + reopens it as "Modifica …". Closing must not cancel the edit.

Applies to every page whose form panel takes `openMobileWhen`: Spese, Entrate, Ricorrenti, Holdings, Clienti, Acquisti pianificati.

## Notes

- `openMobileWhen` (`web/src/components/form-sidebar.tsx`, `OpenMobileWhen`) fires an effect keyed on the editing id. The same id twice does not re-fire it.
- Chosen approach: each "Modifica" tap counts as a new request (for example a counter the page bumps in its `selectX` handler and passes alongside or instead of the id). Rejected: clearing the edit when the drawer closes, because that changes what X means.

## Acceptance

- Steps 1–3 above open the drawer on step 3, on Spese and on at least one other page, at a 390×844 viewport.
- X followed by + still shows the loaded edit.
- Desktop panel behaviour unchanged.
