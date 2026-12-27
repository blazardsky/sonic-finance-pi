import type { Entry, Snapshot } from "./page";

export const MAX_SHORT = 100; // store, payer, Category name
export const MAX_NOTE = 500;

export type NewEntry = Omit<Entry, "uuid" | "created_at">;

/** Returns the entry to store, or the Italian message saying why it is refused. */
export function readEntry(fields: Record<string, string>, snapshot: Snapshot): NewEntry | string {
	const get = (name: string) => (fields[name] ?? "").trim();
	const kind = get("kind");
	if (kind !== "expense" && kind !== "income") return "Tipo di voce non valido.";

	const date = get("date");
	// toISOString round-trip rejects days that do not exist (2026-02-30).
	const parsed = new Date(`${date}T00:00:00Z`);
	if (!/^\d{4}-\d\d-\d\d$/.test(date) || Number.isNaN(parsed.getTime()) || !parsed.toISOString().startsWith(date))
		return "Data non valida.";

	// Parsed as integers so that no amount goes through floating point.
	const amount = /^(\d{1,9})(?:[.,](\d{1,2}))?$/.exec(get("amount"));
	const amount_cents = amount ? Number(amount[1]) * 100 + Number((amount[2] ?? "").padEnd(2, "0")) : 0;
	if (amount_cents <= 0) return "Importo non valido: scrivi un numero sopra zero, per esempio 12,50.";

	const category = snapshot.categories.find((c) => String(c.id) === get("category_id"));
	if (!category || (category.applies_to !== kind && category.applies_to !== "both"))
		return "Scegli una categoria dall'elenco.";

	const payer = get("payer");
	// The Pi refuses any entry without a payer, Incomes included.
	if (!payer) return "Indica chi ha pagato o ricevuto.";
	if (kind === "expense" && !snapshot.payers.includes(payer)) return "Scegli chi ha pagato dall'elenco.";

	const store = kind === "expense" ? get("store") : "";
	const note = get("note");
	if (payer.length > MAX_SHORT || store.length > MAX_SHORT || note.length > MAX_NOTE) return "Testo troppo lungo.";

	return { kind, amount_cents, category_id: category.id, date, store, payer, note };
}

const isLabel = (v: unknown) => typeof v === "string" && v.trim() !== "" && v.length <= MAX_SHORT;

export function readSnapshotBody(body: any): Snapshot | null {
	const { categories, payers } = body ?? {};
	if (!Array.isArray(categories) || !Array.isArray(payers) || !payers.every(isLabel)) return null;
	const valid = categories.every(
		(c) => Number.isSafeInteger(c?.id) && c.id > 0 && isLabel(c.name) && ["expense", "income", "both"].includes(c.applies_to),
	);
	return valid ? { categories, payers } : null;
}
