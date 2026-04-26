document.querySelectorAll(".copy-btn").forEach((button) => {
    button.addEventListener("click", async () => {
        const value = button.dataset.copy || "";
        try {
            await navigator.clipboard.writeText(value);
            const original = button.textContent;
            button.textContent = "Copied";
            setTimeout(() => {
                button.textContent = original;
            }, 1200);
        } catch (_) {
            window.prompt("Másold ki kézzel:", value);
        }
    });
});

async function refreshStatuses() {
    const body = document.body;
    const endpoint = body.dataset.statusApi;
    if (!endpoint) {
        return;
    }

    try {
        const response = await fetch(endpoint, {headers: {"Accept": "application/json"}});
        if (!response.ok) {
            return;
        }

        const payload = await response.json();
        payload.items.forEach((item) => {
            const badge = document.getElementById(`status-${item.player_id}`);
            if (!badge) {
                return;
            }
            badge.textContent = item.status;
            badge.classList.toggle("online", item.status === "ONLINE");
            badge.classList.toggle("offline", item.status !== "ONLINE");
        });
    } catch (_) {
        // A dashboard poll közben a hálózati hiba nem blokkolhatja az admin felületet.
    }
}

refreshStatuses();
setInterval(refreshStatuses, 5000);
