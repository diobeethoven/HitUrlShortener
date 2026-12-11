const $ = (id) => document.getElementById(id);

async function api(method, path, body, retried = false) {
  const headers = body ? { "Content-Type": "application/json" } : {};
  const token = sessionStorage.getItem("klyro-token");
  if (token) headers.Authorization = `Bearer ${token}`;
  const res = await fetch(path, {
    method,
    headers,
    body: body ? JSON.stringify(body) : undefined,
  });
  if (res.status === 401 && !retried) {
    const entered = prompt("API token");
    if (entered) {
      sessionStorage.setItem("klyro-token", entered.trim());
      return api(method, path, body, true);
    }
  }
  if (res.status === 204) return null;
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data.error || `HTTP ${res.status}`);
  return data;
}

function el(tag, props = {}, ...children) {
  const node = Object.assign(document.createElement(tag), props);
  node.append(...children);
  return node;
}

function timeAgo(iso) {
  const s = Math.max(0, (Date.now() - new Date(iso).getTime()) / 1000);
  if (s < 60) return "just now";
  const units = [["y", 31536000], ["d", 86400], ["h", 3600], ["m", 60]];
  for (const [u, sec] of units) if (s >= sec) return `${Math.floor(s / sec)}${u} ago`;
}

async function loadLinks() {
  let links;
  try {
    links = await api("GET", "/api/links");
    $("status").classList.remove("down");
    $("status").lastChild.textContent = "online";
  } catch (err) {
    $("status").classList.add("down");
    $("status").lastChild.textContent = "offline";
    return;
  }
  const tbody = $("rows");
  tbody.replaceChildren();
  $("empty").hidden = links.length > 0;
  $("count").textContent = links.length ? `(${links.length})` : "";
  const now = Date.now();
  for (const l of links) {
    const expired = l.expires_at && new Date(l.expires_at).getTime() < now;
    const del = el("button", { className: "btn-del", textContent: "×", title: `delete /${l.code}` });
    del.onclick = async () => {
      if (!confirm(`Delete /${l.code}?`)) return;
      await api("DELETE", `/api/links/${encodeURIComponent(l.code)}`);
      loadLinks();
    };
    const short = el("td", {}, el("a", { href: l.short_url, target: "_blank", rel: "noopener", textContent: "/" + l.code }));
    if (expired) short.append(el("span", { className: "tag", textContent: "expired" }));
    tbody.append(
      el("tr", { className: expired ? "expired" : "" },
        short,
        el("td", { className: "target", title: l.url, textContent: l.url }),
        el("td", { className: "num", textContent: l.clicks }),
        el("td", { className: "when", title: new Date(l.created_at).toLocaleString(), textContent: timeAgo(l.created_at) }),
        el("td", { className: "num" }, del),
      ),
    );
  }
}

$("form").addEventListener("submit", async (e) => {
  e.preventDefault();
  $("error").hidden = true;
  $("result").hidden = true;
  try {
    const link = await api("POST", "/api/links", {
      url: $("url").value,
      alias: $("alias").value.trim(),
      expires_in_hours: Number($("expires").value),
    });
    $("short").href = link.short_url;
    $("short").textContent = link.short_url;
    $("result").hidden = false;
    $("url").value = "";
    $("alias").value = "";
    loadLinks();
  } catch (err) {
    $("error").textContent = err.message;
    $("error").hidden = false;
  }
});

$("copy").addEventListener("click", async () => {
  try {
    await navigator.clipboard.writeText($("short").textContent);
    $("copy").textContent = "copied ✓";
  } catch {
    $("copy").textContent = "failed";
  }
  setTimeout(() => ($("copy").textContent = "copy"), 1500);
});

$("refresh").addEventListener("click", loadLinks);
$("origin").textContent = location.origin;
loadLinks();
