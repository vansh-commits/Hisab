import type { MetalRate, Page, PartyBalance, PurchaseBill, PurchaseComputed, Warning } from "@hisab/api";
import { useEffect, useState } from "react";
import { Link, useRevalidator } from "react-router";
import { fmtDate } from "../components/bills";
import { Badge, Button, Empty, Field, PageTitle, Select } from "../components/ui";
import { api, ApiError } from "../lib/api";
import { fmtINR, parseScaled, plain, toMilliPct } from "../lib/money";
import type { Route } from "./+types/app.purchases";
import { readOnly, useMe } from "./app";

export async function clientLoader() {
  const [b, p, r] = await Promise.all([api<Page<PurchaseBill>>("/purchase-bills"), api<{ items: PartyBalance[] }>("/parties/balances"), api<{ items: MetalRate[] }>("/metal-rates")]);
  return { bills: b.items, parties: p.items, rates: r.items };
}

export default function Purchases({ loaderData: d }: Route.ComponentProps) {
  const me = useMe();
  const [open, setOpen] = useState(false);
  return (
    <>
      <PageTitle title="Purchase bills" action={!readOnly(me) && <Button onClick={() => setOpen(!open)}>{open ? "Close" : "+ Record purchase"}</Button>} />
      <p className="mb-4 text-sm text-ink/70">Enter the bill your bullion dealer or wholesaler gave you. The GST on it is your input tax credit (see Reports → Input GST).</p>
      {open && <PurchaseForm d={d} done={() => setOpen(false)} />}
      {d.bills.length ? (
        <ul className="stagger divide-y divide-gold-400/30 overflow-hidden rounded-2xl border border-gold-400/40 bg-white">
          {d.bills.map((b) => (
            <li key={b.id} className="flex items-center gap-3 px-4 py-3">
              <div className="min-w-0 flex-1">
                <div className="flex items-center gap-2">
                  <span className="font-mono text-sm">{b.supplier_bill_no}</span>
                  {b.status === "cancelled" && <Badge kind="cancelled">cancelled</Badge>}
                  <span className="text-xs text-ink/60">{b.settlement === "paid" ? `Paid ${b.paid_mode ?? ""}` : "On account"}</span>
                </div>
                <div className="truncate text-sm text-ink/70">
                  <Link to={`/app/customers/${b.party_id}`} className="underline">{b.supplier_name}</Link> · {fmtDate(b.bill_date)}
                  {b.net_weight_mg > 0 && ` · ${plain(b.net_weight_mg, 3)} g`} · GST {fmtINR(b.cgst_paise + b.sgst_paise + b.igst_paise)}
                </div>
              </div>
              <div className="money text-right font-semibold">{fmtINR(b.total_paise)}</div>
              {b.status === "issued" && !readOnly(me) && <CancelPurchase id={b.id} />}
            </li>
          ))}
        </ul>
      ) : (
        <Empty>No purchase bills yet.</Empty>
      )}
    </>
  );
}

function CancelPurchase({ id }: { id: string }) {
  const { revalidate } = useRevalidator();
  return (
    <button className="text-xs text-maroon-700" onClick={async () => { const r = prompt("Reason for cancelling?"); if (r) { await api(`/purchase-bills/${id}/cancel`, { method: "POST", body: { reason: r } }); revalidate(); } }}>
      Cancel
    </button>
  );
}

type Row = { description: string; hsn: string; purity: string; gross: string; net: string; rate: string; amount: string; gst: string };

function PurchaseForm({ d, done }: { d: { parties: PartyBalance[]; rates: MetalRate[] }; done: () => void }) {
  const { revalidate } = useRevalidator();
  const rate24 = plain(d.rates.find((r) => r.metal === "24K")?.rate_paise, 2);
  const blank: Row = { description: "Gold bar", hsn: "7108", purity: "999", gross: "", net: "", rate: rate24, amount: "", gst: "3" };
  const [rows, setRows] = useState<Row[]>([blank]);
  const [party, setParty] = useState("");
  const [billNo, setBillNo] = useState("");
  const [date, setDate] = useState(new Date().toLocaleDateString("en-CA"));
  const [roundOff, setRoundOff] = useState("");
  const [settlement, setSettlement] = useState<"paid" | "on_account">("paid");
  const [mode, setMode] = useState("bank");
  const [calc, setCalc] = useState<PurchaseComputed | null>(null);
  const [err, setErr] = useState<Record<string, string>>({});
  const [warn, setWarn] = useState<Warning[]>([]);
  const [busy, setBusy] = useState(false);
  const lines = rows.map((r) => ({
    description: r.description, hsn: r.hsn, purity: r.purity || null, gross_weight_mg: parseScaled(r.gross, 3) ?? 0, net_weight_mg: parseScaled(r.net, 3) ?? 0,
    rate_paise: parseScaled(r.rate, 2) ?? 0, taxable_paise: parseScaled(r.amount, 2) ?? 0, gst_rate: toMilliPct(r.gst) ?? 0,
  }));
  const body = { party_id: party, supplier_bill_no: billNo, bill_date: date, lines, round_off_paise: parseScaled(roundOff, 2) ?? 0, settlement, paid_mode: settlement === "paid" ? mode : null };
  const key = JSON.stringify([party, lines, body.round_off_paise]);
  useEffect(() => {
    if (!party) return setCalc(null);
    const t = setTimeout(() => api<PurchaseComputed>("/purchase-bills/compute", { method: "POST", body }).then(setCalc, () => setCalc(null)), 300);
    return () => clearTimeout(t);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key]);
  const setRow = (i: number, p: Partial<Row>) => setRows(rows.map((r, j) => (j === i ? { ...r, ...p } : r)));
  async function save() {
    setBusy(true);
    try {
      const r = await api<{ warnings: Warning[] }>("/purchase-bills", { method: "POST", body });
      if (r.warnings.length) {
        setWarn(r.warnings);
        await revalidate();
        return;
      }
      await revalidate();
      done();
    } catch (e) {
      if (e instanceof ApiError) setErr({ ...e.fields, _: e.message });
    } finally {
      setBusy(false);
    }
  }
  if (warn.length) {
    return (
      <div className="mb-6 space-y-2 rounded-2xl border border-gold-400/40 bg-white p-4">
        <p className="font-semibold">Purchase saved.</p>
        {warn.map((w) => <p key={w.code} className="rounded-lg bg-gold-100 px-2 py-1 text-sm">⚠ {w.message}</p>)}
        <Button onClick={done}>OK</Button>
      </div>
    );
  }
  return (
    <div className="mb-6 space-y-3 rounded-2xl border border-gold-400/40 bg-white p-4">
      <div className="grid grid-cols-2 gap-3 sm:grid-cols-3">
        <Select className="col-span-2 sm:col-span-1" label="Supplier" value={party} onChange={(e) => setParty(e.target.value)} error={err.party_id}>
          <option value="">Choose supplier…</option>
          {d.parties.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
        </Select>
        <Field label="Supplier's bill no" value={billNo} maxLength={30} onChange={(e) => setBillNo(e.target.value)} error={err.supplier_bill_no} />
        <Field label="Bill date" type="date" value={date} onChange={(e) => setDate(e.target.value)} error={err.bill_date} />
      </div>
      <p className="text-xs text-ink/60">Supplier not listed? <Link to="/app/customers" className="underline">Add them in Customers</Link> with their GSTIN.</p>
      {rows.map((r, i) => (
        <div key={i} className="grid grid-cols-6 gap-3 border-t border-gold-400/30 pt-3">
          <div className="col-span-3"><Field label="Description" value={r.description} onChange={(e) => setRow(i, { description: e.target.value })} /></div>
          <div className="col-span-2"><Select label="HSN" value={r.hsn} onChange={(e) => setRow(i, { hsn: e.target.value })} error={err[`lines[${i}].hsn`]}>
            <option value="7108">7108 Gold</option><option value="7106">7106 Silver</option><option value="7113">7113 Jewellery</option>
          </Select></div>
          <div className="col-span-1"><Field label="Purity" value={r.purity} onChange={(e) => setRow(i, { purity: e.target.value })} /></div>
          <div className="col-span-2"><Field label="Gross (g)" inputMode="decimal" value={r.gross} onChange={(e) => setRow(i, { gross: e.target.value })} /></div>
          <div className="col-span-2"><Field label="Net (g)" inputMode="decimal" value={r.net} onChange={(e) => setRow(i, { net: e.target.value })} error={err[`lines[${i}].net_weight_mg`]} /></div>
          <div className="col-span-2"><Field label="Rate ₹/g" inputMode="decimal" value={r.rate} onChange={(e) => setRow(i, { rate: e.target.value })} /></div>
          <div className="col-span-4"><Field label="Amount before GST" prefix="₹" inputMode="decimal" value={r.amount} placeholder={calc ? plain(calc.line_taxable_paise[i], 2) : "net × rate"}
            hint="Leave empty to use net × rate; type it if the bill shows a different amount" onChange={(e) => setRow(i, { amount: e.target.value })} error={err[`lines[${i}].taxable_paise`]} /></div>
          <div className="col-span-2"><Field label="GST %" inputMode="decimal" value={r.gst} onChange={(e) => setRow(i, { gst: e.target.value })} error={err[`lines[${i}].gst_rate`]} /></div>
        </div>
      ))}
      <button className="text-sm text-gold-600 underline" onClick={() => setRows([...rows, blank])}>+ Another line</button>
      <div className="grid grid-cols-2 gap-3 sm:grid-cols-3">
        <Field label="Round off (as on bill)" prefix="₹" inputMode="decimal" value={roundOff} placeholder="0.00" onChange={(e) => setRoundOff(e.target.value)} error={err.round_off_paise} />
        <Select label="Settlement" value={settlement} onChange={(e) => setSettlement(e.target.value as "paid" | "on_account")}>
          <option value="paid">Paid now</option>
          <option value="on_account">On account (pay later)</option>
        </Select>
        {settlement === "paid" && (
          <Select label="Paid by" value={mode} onChange={(e) => setMode(e.target.value)} error={err.paid_mode}>
            <option value="bank">Bank</option><option value="upi">UPI</option><option value="cheque">Cheque</option><option value="cash">Cash</option>
          </Select>
        )}
      </div>
      {calc && (
        <dl className="money grid grid-cols-2 gap-x-4 gap-y-1 rounded-xl bg-gold-100/60 p-3 text-sm">
          <dt>Taxable</dt><dd className="text-right">{fmtINR(calc.taxable_paise)}</dd>
          {calc.supply_type === "intra"
            ? <><dt>CGST</dt><dd className="text-right">{fmtINR(calc.cgst_paise)}</dd><dt>SGST</dt><dd className="text-right">{fmtINR(calc.sgst_paise)}</dd></>
            : <><dt>IGST</dt><dd className="text-right">{fmtINR(calc.igst_paise)}</dd></>}
          {calc.round_off_paise !== 0 && <><dt>Round off</dt><dd className="text-right">{fmtINR(calc.round_off_paise)}</dd></>}
          {!calc.registered && <p className="col-span-2 text-xs text-maroon-700">This supplier has no GSTIN, so no GST is added and there's no input tax credit.</p>}
        </dl>
      )}
      <div className="flex items-center justify-between">
        <span className="money text-xl font-bold">{calc ? fmtINR(calc.total_paise) : "—"}</span>
        <Button onClick={save} disabled={!calc || busy}>{busy ? "Saving…" : "Save purchase"}</Button>
      </div>
      {err._ && <p className="text-sm text-maroon-700">{err._}</p>}
    </div>
  );
}
