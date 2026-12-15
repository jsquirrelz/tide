import { useEffect, useRef, useState, type ReactNode } from "react";
import { layoutKey, loadLayout, paneTypes, parseLayout, preset, type DockState, type Pane } from "./layout";

export default function DockLayout({ render, scopeLabel }: { render: (pane: Pane, setPin: (pin?: Pane["pin"]) => void) => ReactNode; scopeLabel: (pane: Pane, setPin: (pin?: Pane["pin"]) => void) => ReactNode }) {
  const [layout, setLayout] = useState(loadLayout);
  const [focus, setFocus] = useState<string | null>(null);
  const [active, setActive] = useState("pane-0");
  const [menu, setMenu] = useState(false);
  const [saveName, setSaveName] = useState("");
  const [notice, setNotice] = useState("");
  const dock = useRef<HTMLDivElement>(null);
  useEffect(() => { try { localStorage.setItem(layoutKey, JSON.stringify(layout)); } catch { setNotice("Layout could not be saved locally"); } }, [layout]);
  useEffect(() => { const escape = (e: KeyboardEvent) => { if (e.key === "Escape") { setFocus(null); setMenu(false); } }; window.addEventListener("keydown", escape); return () => window.removeEventListener("keydown", escape); }, []);
  function changePane(id: string, patch: Partial<Pane>) { setLayout(l => ({ ...l, panes: l.panes.map(p => p.id === id ? { ...p, ...patch } : p) })); }
  function resize(axis: "columns" | "top", index: number, delta: number) {
    setLayout(l => {
      if (axis === "top") return { ...l, top: Math.max(25, Math.min(75, l.top + delta)) };
      const columns: DockState["columns"] = [...l.columns];
      const shift = Math.max(18 - columns[index], Math.min(columns[index + 1] - 18, delta));
      columns[index] += shift; columns[index + 1] -= shift;
      return { ...l, columns };
    });
  }
  function separator(axis: "columns" | "top", index: number) {
    const horizontal = axis === "top";
    const value = horizontal ? layout.top : layout.columns[index];
    const minimum = horizontal ? 25 : 18;
    const maximum = horizontal ? 75 : value + layout.columns[index + 1] - minimum;
    return <div key={`${axis}-${index}`} className={`tide-resize ${horizontal ? "tide-resize--row" : "tide-resize--column"}`} role="separator" tabIndex={0} aria-label={horizontal ? "Top pane height" : `Column ${index + 1} width`} aria-orientation={horizontal ? "horizontal" : "vertical"} aria-valuemin={minimum} aria-valuemax={Math.round(maximum)} aria-valuenow={Math.round(value)} aria-valuetext={`${Math.round(value)}%`}
      style={horizontal ? { gridColumn: "1 / -1", gridRow: 2 } : { gridColumn: index === 0 ? 2 : 4, gridRow: "1 / -1" }}
      onKeyDown={e => {
        const [decrease, increase] = horizontal ? ["ArrowUp", "ArrowDown"] : ["ArrowLeft", "ArrowRight"];
        const step = e.shiftKey ? 5 : 1;
        let delta: number;
        switch (e.key) {
          case "Home": delta = minimum - value; break;
          case "End": delta = maximum - value; break;
          case decrease: delta = -step; break;
          case increase: delta = step; break;
          default: return;
        }
        e.preventDefault();
        resize(axis, index, delta);
      }}
      onPointerDown={e => { e.currentTarget.setPointerCapture(e.pointerId); }}
      onPointerMove={e => { if (!e.currentTarget.hasPointerCapture(e.pointerId) || !dock.current) return; const rect = dock.current.getBoundingClientRect(); resize(axis, index, (horizontal ? e.movementY / rect.height : e.movementX / rect.width) * 100); }}
      onPointerUp={e => { if (e.currentTarget.hasPointerCapture(e.pointerId)) e.currentTarget.releasePointerCapture(e.pointerId); }} />;
  }
  function save(restore: boolean) {
    const name = saveName.trim().slice(0, 60);
    if (!name) { setNotice("Enter a layout name"); return; }
    try {
      const key = `tide.workbench.saved.${encodeURIComponent(name)}`;
      if (restore) { const saved = parseLayout(JSON.parse(localStorage.getItem(key) ?? "null")); if (!saved) { setNotice("Saved layout missing or invalid"); return; } setLayout(saved); setFocus(null); }
      else localStorage.setItem(key, JSON.stringify(layout));
      setNotice(`${restore ? "Restored" : "Saved"} ${name} locally`);
    } catch { setNotice("Local layout storage unavailable"); }
  }
  const visible = layout.panes.filter(p => !p.hidden);
  const compactActive = visible.some(p => p.id === active) ? active : visible[0].id;
  return <>
    <div className="tide-layout-bar"><button onClick={() => setMenu(!menu)} aria-expanded={menu}>Layout</button><nav aria-label="Pane access">{visible.map(p => <button key={p.id} aria-pressed={compactActive === p.id} onClick={() => { setActive(p.id); if (focus) setFocus(p.id); document.getElementById(p.id)?.focus(); }}>{p.type}</button>)}</nav>{focus && <button onClick={() => setFocus(null)}>Restore panes · Esc</button>}<span role="status">{notice}</span></div>
    {menu && <div className="tide-layout-menu" aria-label="Layout options">
      <div>{["Default", "Monitor", "Debug", "Review"].map(name => <button key={name} onClick={() => { setLayout(previous => preset(name, previous)); setFocus(null); }}>{name}</button>)}</div>
      <div>{layout.panes.map(p => <label key={p.id}><input type="checkbox" checked={!p.hidden} disabled={!p.hidden && visible.length === 1} onChange={() => changePane(p.id, { hidden: !p.hidden })} />{p.type}</label>)}</div>
      <label>Local layout name <input value={saveName} maxLength={60} onChange={e => setSaveName(e.target.value)} /></label><button onClick={() => save(false)}>Save</button><button onClick={() => save(true)}>Restore</button><button onClick={() => { setLayout(previous => preset("Default", previous)); setFocus(null); setNotice("Default layout restored"); }}>Reset</button>
    </div>}
    <div ref={dock} className={`tide-dock ${focus ? "tide-dock--focused" : ""}`} style={{ gridTemplateColumns: `${layout.columns[0]}fr 5px ${layout.columns[1]}fr 5px ${layout.columns[2]}fr`, gridTemplateRows: `${layout.top}fr 5px ${100 - layout.top}fr` }}>
      {layout.panes.map((p, i) => <section key={p.id} id={p.id} tabIndex={-1} aria-label={p.type} className="tide-panel" hidden={p.hidden || Boolean(focus && focus !== p.id)} data-active={p.id === compactActive} style={{ gridColumn: focus ? "1 / -1" : (i % 3) * 2 + 1, gridRow: focus ? "1 / -1" : i < 3 ? 1 : 3 }}>
        <header><select aria-label={`Pane ${i + 1} type`} value={p.type} onChange={e => changePane(p.id, { type: e.target.value as Pane["type"] })}>{paneTypes.map(type => <option key={type}>{type}</option>)}</select>{scopeLabel(p, pin => changePane(p.id, { pin }))}<button title="Move pane left" aria-label={`Move ${p.type} earlier`} disabled={i === 0} onClick={() => setLayout(l => { const panes = [...l.panes]; [panes[i - 1], panes[i]] = [panes[i], panes[i - 1]]; return { ...l, panes }; })}>←</button><button aria-label={`Focus ${p.type}`} onClick={() => { setActive(p.id); setFocus(focus === p.id ? null : p.id); }}>⤢</button><button aria-label={`Hide ${p.type}`} disabled={visible.length === 1} onClick={() => { changePane(p.id, { hidden: true }); setFocus(null); }}>×</button></header>
        <div className="tide-panel__body">{render(p, pin => changePane(p.id, { pin }))}</div>
      </section>)}
      {!focus && [separator("columns", 0), separator("columns", 1), separator("top", 0)]}
    </div>
  </>;
}
