
const $ = id => document.getElementById(id);

const content = $("content");
const label = $("label");
const entries = $("entries");

let submissions = [];
let toastTimer;

label.value = localStorage.getItem("pasteboard-label") || "";

label.addEventListener("input", () => {
    localStorage.setItem("pasteboard-label", label.value);
});

function toast(message) {
    const el = $("toast");
    el.textContent = message;
    el.classList.add("show");

    clearTimeout(toastTimer);

    toastTimer = setTimeout(() => {
        el.classList.remove("show");
    }, 1800);
}

function setConnection(online) {
    $("statusDot").classList.toggle("online", online);
    $("connectionStatus").textContent =
        online ? "Connected" : "Reconnecting";
}

function formatTime(value) {
    return new Date(value).toLocaleString();
}

async function api(path, options = {}) {
    const response = await fetch(path, {
        ...options,
        headers: {
            "Content-Type": "application/json",
            ...options.headers
        }
    });

    if (!response.ok) {
        throw new Error(await response.text());
    }

    if (response.status === 204) return null;

    return response.json();
}

async function loadEntries() {
    submissions = await api("/api/submissions");
    render();
}

function render() {
    const query = $("search").value.toLowerCase();

    const filtered = submissions.filter(item =>
        item.content.toLowerCase().includes(query) ||
        item.label.toLowerCase().includes(query)
    );

    entries.replaceChildren();

    $("entryCount").textContent =
        `${filtered.length} submissions`;

    $("emptyState").hidden = filtered.length !== 0;

    for (const item of filtered) {
        const card = document.createElement("article");
        card.className = "entry";

        const top = document.createElement("div");
        top.className = "entry-top";

        const hostname = document.createElement("span");
        hostname.className = "entry-label";
        hostname.textContent = item.label || "UNLABELLED";

        const time = document.createElement("time");
        time.className = "entry-time";
        time.textContent = formatTime(item.created_at);

        top.append(hostname, time);

        const body = document.createElement("pre");
        body.className = "entry-content";
        body.textContent = item.content;

        const bottom = document.createElement("div");
        bottom.className = "entry-bottom";

        const id = document.createElement("span");
        id.className = "entry-id";
        id.textContent = `#${item.id}`;

        const buttons = document.createElement("div");
        buttons.className = "entry-buttons";

        const copy = document.createElement("button");
        copy.textContent = "Copy";
        copy.onclick = () => copyText(item.content);

        const remove = document.createElement("button");
        remove.textContent = "Delete";
        remove.onclick = () => deleteEntry(item.id);

        buttons.append(copy, remove);
        bottom.append(id, buttons);

        card.append(top, body, bottom);
        entries.append(card);
    }
}

async function submitEntry() {
    const text = content.value;

    if (!text.trim()) {
        $("formMessage").textContent = "Enter some text first.";
        content.focus();
        return;
    }

    const button = $("submitButton");
    button.disabled = true;
    $("formMessage").textContent = "";

    try {
        await api("/api/submissions", {
            method: "POST",
            body: JSON.stringify({
                content: text,
                label: label.value.trim()
            })
        });

        content.value = "";
        $("charCount").textContent = "0 characters";

        await loadEntries();

        toast("Submission saved");
        content.focus();

    } catch (error) {
        $("formMessage").textContent = error.message;

    } finally {
        button.disabled = false;
    }
}

async function deleteEntry(id) {
    if (!confirm(`Delete submission #${id}?`)) return;

    try {
        await api(`/api/submissions/${id}`, {
            method: "DELETE"
        });

        await loadEntries();
        toast("Submission deleted");

    } catch (error) {
        toast(error.message);
    }
}

async function clearAll() {
    if (!submissions.length) return;

    if (!confirm("Delete ALL submissions? This cannot be undone.")) {
        return;
    }

    try {
        await api("/api/submissions", {
            method: "DELETE"
        });

        await loadEntries();
        toast("All submissions cleared");

    } catch (error) {
        toast(error.message);
    }
}

async function copyText(text) {
    try {
        await navigator.clipboard.writeText(text);
        toast("Copied to clipboard");

    } catch {
        const temp = document.createElement("textarea");
        temp.value = text;
        document.body.append(temp);
        temp.select();

        const success = document.execCommand("copy");
        temp.remove();

        toast(success ? "Copied" : "Copy failed");
    }
}

function connectEvents() {
    const events = new EventSource("/api/events");

    events.addEventListener("connected", () => {
        setConnection(true);
    });

    events.addEventListener("changed", () => {
        loadEntries().catch(() => setConnection(false));
    });

    events.onopen = () => setConnection(true);
    events.onerror = () => setConnection(false);
}

$("submitButton").addEventListener("click", submitEntry);
$("clearButton").addEventListener("click", clearAll);
$("search").addEventListener("input", render);

content.addEventListener("input", () => {
    $("charCount").textContent =
        `${content.value.length} characters`;
});

content.addEventListener("keydown", event => {
    if ((event.ctrlKey || event.metaKey) && event.key === "Enter") {
        submitEntry();
    }
});

loadEntries()
    .then(connectEvents)
    .catch(error => {
        setConnection(false);
        $("formMessage").textContent = error.message;
        connectEvents();
    });
