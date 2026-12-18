import type { Metal, MetalAccount, MetalEntry } from "@hisab/api";
import { useState } from "react";
import { fmtDate } from "./bills";
import { Badge, Button, Field, Select } from "./ui";
import { api, ApiError } from "../lib/api";
import { parseScaled, toMilliPct } from "../lib/money";

// Customer metal account (paid add-on). Balances are pure milligrams per metal.
export const METALS: { value: Metal; label: string }[] = [
  { value: "gold", label: "Gold · सोना" },
  { value: "silver", label: "Silver · चाँदी" },
  { value: "other", label: "Other · अन्य" },
];
export const metalName = (m: string) => METALS.find((x) => x.value === m)?.label ?? m;

// mg → "91.600"
export const grams = (mg: number) => (mg / 1000).toFixed(3);
// Mirror of tax.PureMg: gross × purity, half-up to the mg.
export const pureMg = (grossMg: number, purityMilli: number) => Math.round((grossMg * purityMilli) / 100000);

const KIND: Record<MetalEntry["kind"], string> = { deposit: "Deposit · जमा", return: "Returned · वापसी", bill: "Used in bill · बिल में" };

// MetalForm records a deposit or a return for one customer (or lets you pick one), or edits an existing one.
export function MetalForm({ kind, partyId, parties, edit, done }: { kind: "deposit" | "return"; partyId?: string; parties?: { id: string; name: string }[]; edit?: MetalEntry; done: () => void }) {
  const [f, setF] = useState(edit
    ? { party: edit.party_id, metal: edit.metal, purity: String(edit.purity_milli / 1000), gross: grams(edit.gross_mg), date: edit.entry_date.slice(0, 10), note: edit.description }
    : { party: partyId ?? "", metal: "gold" as Metal, purity: kind === "deposit" ? "91.6" : "", gross: "", date: new Date().toLocaleDateString("en-CA"), note: "" });
  const [err, setErr] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);
  const g = parseScaled(f.gross, 3);
  const p = toMilliPct(f.purity);
  async function save(e: React.FormEvent) {
    e.preventDefault();
    if (!f.party) return setErr({ party: "Pick a customer · ग्राहक चुनें" });
    if (edit && !confirm(`Update receipt ${edit.receipt_no}?\nThis changes the customer's metal balance. Any printed copy of this receipt will no longer match.\n\nरसीद ${edit.receipt_no} बदलें?\nइससे ग्राहक का धातु बैलेंस बदल जाएगा। छपी हुई रसीद अब मेल नहीं खाएगी।`)) return;
    setBusy(true);
    const body = { metal: f.metal, purity_milli: p ?? 0, gross_mg: g ?? 0, entry_date: f.date, description: f.note };
    try {
      if (edit) await api(`/metal-entries/${edit.id}`, { method: "PUT", body });
      else await api(`/parties/${f.party}/metal/${kind === "deposit" ? "deposits" : "returns"}`, { method: "POST", body });
      done();
    } catch (x) {
      if (x instanceof ApiError) setErr({ ...x.fields, form: x.fields && Object.keys(x.fields).length ? "" : x.message });
      else throw x;
    } finally {
      setBusy(false);
    }
  }
  return (
    <form onSubmit={save} className="grid gap-3 sm:grid-cols-2">
      {parties && (
        <Select label="Customer · ग्राहक" value={f.party} onChange={(e) => setF({ ...f, party: e.target.value })} error={err.party}>
          <option value="">Choose…</option>
          {parties.map((x) => <option key={x.id} value={x.id}>{x.name}</option>)}
        </Select>
      )}
      <Select label="Metal · धातु" value={f.metal} onChange={(e) => setF({ ...f, metal: e.target.value as Metal })} error={err.metal}>
        {METALS.map((m) => <option key={m.value} value={m.value}>{m.label}</option>)}
      </Select>
      <Field label="Purity % · शुद्धता" inputMode="decimal" placeholder="91.6" value={f.purity} onChange={(e) => setF({ ...f, purity: e.target.value })} error={err.purity_milli} />
      <Field label="Gross weight (g) · वज़न" inputMode="decimal" value={f.gross} onChange={(e) => setF({ ...f, gross: e.target.value })} error={err.gross_mg}
        hint={g && p ? <>Pure · शुद्ध: <b>{grams(pureMg(g, p))} g</b></> : undefined} />
      <Field label="Date · तारीख" type="date" value={f.date} onChange={(e) => setF({ ...f, date: e.target.value })} error={err.entry_date} />
      <Field label="Note · विवरण" value={f.note} maxLength={200} onChange={(e) => setF({ ...f, note: e.target.value })} error={err.description} />
      {err.form && <p className="text-sm text-maroon-700 sm:col-span-2" role="alert">{err.form}</p>}
      <div className="sm:col-span-2"><Button disabled={busy}>{edit ? `Update ${edit.receipt_no} · बदलें` : kind === "deposit" ? "Save deposit · जमा करें" : "Save return · वापसी दर्ज करें"}</Button></div>
    </form>
  );
}

// MetalAccountCard: balances, history and actions for one customer.
export function MetalAccountCard({ partyId, account, readOnly, changed }: { partyId: string; account: MetalAccount; readOnly: boolean; changed: () => void }) {
  const [open, setOpen] = useState<"deposit" | "return" | null>(null);
  const [editing, setEditing] = useState<MetalEntry | null>(null);
  const bal = METALS.filter((m) => account.balances[m.value]);
  async function remove(e: MetalEntry) {
    const w = `${e.status === "issued" ? `${grams(Math.abs(e.pure_mg))} g pure ${e.metal} will ${e.pure_mg > 0 ? "come off" : "go back on"} the customer's balance. ` : ""}This cannot be undone. To keep a record, use Cancel instead.`;
    if (!confirm(`Permanently delete receipt ${e.receipt_no}?\n${w}\n\nरसीद ${e.receipt_no} हमेशा के लिए हटाएँ? यह वापस नहीं होगा। रिकॉर्ड रखना हो तो "Cancel" करें।`)) return;
    try {
      await api(`/metal-entries/${e.id}`, { method: "DELETE" });
      changed();
    } catch (x) {
      if (x instanceof ApiError) alert(x.message);
      else throw x;
    }
  }
  async function cancel(id: string) {
    const reason = prompt("Reason for cancelling? · रद्द करने का कारण?");
    if (!reason) return;
    try {
      await api(`/metal-entries/${id}/cancel`, { method: "POST", body: { reason } });
      changed();
    } catch (x) {
      if (x instanceof ApiError) alert(x.message);
      else throw x;
    }
  }
  return (
    <section className="rounded-2xl border border-gold-400/40 bg-white p-4">
      <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
        <h2 className="font-semibold">Metal account · धातु खाता</h2>
        {!readOnly && (
          <div className="flex gap-2">
            <Button variant="ghost" onClick={() => setOpen(open === "deposit" ? null : "deposit")}>Receive · जमा</Button>
            <Button variant="ghost" onClick={() => setOpen(open === "return" ? null : "return")}>Return · वापस</Button>
          </div>
        )}
      </div>
      <div className="mb-3 flex flex-wrap gap-3">
        {bal.length ? bal.map((m) => (
          <div key={m.value} className="rounded-xl bg-gold-100 px-3 py-2">
            <div className="text-xs text-ink/60">Pure {m.label}</div>
            <div className="money text-lg font-semibold">{grams(account.balances[m.value]!)} g</div>
          </div>
        )) : <p className="text-sm text-ink/60">No metal held · कोई धातु जमा नहीं</p>}
      </div>
      {open && <div className="mb-3 rounded-xl border border-gold-400/40 p-3"><MetalForm kind={open} partyId={partyId} done={() => { setOpen(null); changed(); }} /></div>}
      {editing && (
        <div className="mb-3 rounded-xl border border-gold-400/40 p-3">
          <div className="mb-2 flex justify-between text-sm font-semibold">Edit {editing.receipt_no} · बदलें <button className="cursor-pointer text-ink/60" onClick={() => setEditing(null)}>Close</button></div>
          <MetalForm key={editing.id} kind={editing.kind as "deposit" | "return"} edit={editing} done={() => { setEditing(null); changed(); }} />
        </div>
      )}
      {account.entries.length > 0 && (
        <div className="overflow-x-auto">
          <table className="money w-full text-sm">
            <thead className="bg-gold-100 text-left">
              <tr><th className="px-2 py-2">Date</th><th>Entry</th><th className="text-right">Gross g</th><th className="text-right">Purity</th><th className="text-right">Pure g</th><th /></tr>
            </thead>
            <tbody>
              {account.entries.map((e) => (
                <tr key={e.id} className={`border-t border-gold-400/30 ${e.status === "cancelled" ? "text-ink/40 line-through" : ""}`}>
                  <td className="whitespace-nowrap px-2 py-2">{fmtDate(e.entry_date)}</td>
                  <td>
                    {KIND[e.kind]} · {metalName(e.metal)} {e.kind === "bill" ? <a className="text-gold-600 underline" href={`/app/bills/${e.invoice_id}`}>{e.invoice_no}</a> : e.receipt_no}
                    {e.description && <span className="text-ink/60"> · {e.description}</span>}
                    {e.status === "cancelled" && <> <Badge kind="cancelled">cancelled</Badge></>}
                  </td>
                  <td className="text-right">{grams(e.gross_mg)}</td>
                  <td className="text-right">{e.purity_milli / 1000}%</td>
                  <td className={`text-right font-semibold ${e.pure_mg < 0 ? "text-maroon-700" : "text-green-800"}`}>{e.pure_mg > 0 ? "+" : ""}{grams(e.pure_mg)}</td>
                  <td className="whitespace-nowrap px-2 text-right">
                    {e.kind !== "bill" && <a className="text-xs text-gold-600 underline" href={`/api/metal-entries/${e.id}/pdf`} target="_blank" rel="noreferrer">Receipt</a>}
                    {e.kind !== "bill" && e.status === "issued" && !readOnly && <>
                      <button className="ml-2 cursor-pointer text-xs text-gold-600 underline" onClick={() => { setOpen(null); setEditing(e); }}>Edit</button>
                      <button className="ml-2 cursor-pointer text-xs text-maroon-700" onClick={() => cancel(e.id)}>Cancel</button>
                    </>}
                    {e.kind !== "bill" && !readOnly && <button className="ml-2 cursor-pointer text-xs text-maroon-700 underline" onClick={() => remove(e)}>Delete</button>}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  );
}
