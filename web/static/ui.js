// X Mover — UI 工具函数和进度管理
// 所有模块共享的命名空间
var XM = window.XM = window.XM || {};

(function () {
    "use strict";

    var MAX_VISIBLE = 3;
    var historyCollapsed = true;
    var receivedCollapsed = true;
    var transferItems = []; // unified history: {id, name, dir, status, el}
    var receivedItems = []; // received items history for collapsing

    function $(id) { return document.getElementById(id); }
    function show(el) { if (el) el.classList.remove("hidden"); }
    function hide(el) { if (el) el.classList.add("hidden"); }

    function setStatus(state, text) {
        var el = $("connection-status");
        if (el) el.className = "status " + state;
        var st = $("status-text");
        if (st) st.textContent = text;
    }

    function isWeChat() { return /MicroMessenger/i.test(navigator.userAgent); }

    function esc(s) {
        var d = document.createElement("div");
        d.appendChild(document.createTextNode(s || ""));
        return d.innerHTML;
    }

    function fmtSize(bytes) {
        if (bytes < 1024) return bytes + " B";
        if (bytes < 1024 * 1024) return (bytes / 1024).toFixed(1) + " KB";
        if (bytes < 1024 * 1024 * 1024) return (bytes / (1024 * 1024)).toFixed(1) + " MB";
        return (bytes / (1024 * 1024 * 1024)).toFixed(2) + " GB";
    }

    function bufToBase64(buf) {
        var bytes = new Uint8Array(buf);
        return uint8ToBase64(bytes);
    }

    function uint8ToBase64(u8) {
        var CHUNK = 8192;
        var str = "";
        for (var i = 0; i < u8.length; i += CHUNK) {
            var slice = u8.subarray(i, Math.min(i + CHUNK, u8.length));
            str += String.fromCharCode.apply(null, slice);
        }
        return btoa(str);
    }

    function concatBytes(arrays) {
        var total = 0;
        for (var i = 0; i < arrays.length; i++) total += arrays[i].length;
        var result = new Uint8Array(total);
        var offset = 0;
        for (var j = 0; j < arrays.length; j++) {
            result.set(arrays[j], offset);
            offset += arrays[j].length;
        }
        return result;
    }

    function randId() {
        var arr = new Uint8Array(16);
        if (window.crypto && window.crypto.getRandomValues) {
            window.crypto.getRandomValues(arr);
        } else {
            for (var i = 0; i < 16; i++) arr[i] = Math.floor(Math.random() * 256);
        }
        var hex = "";
        for (var j = 0; j < arr.length; j++) hex += ("0" + arr[j].toString(16)).slice(-2);
        return hex;
    }

    function showError(msg) {
        console.error("[X Mover]", msg);
    }

    // ========== PROGRESS + HISTORY ==========
    function updateProgress(id, name, progress, status) {
        if (!id) return;
        show($("progress-section"));
        var list = $("progress-list");
        var item = document.getElementById("prog-" + id);
        if (!item) {
            item = document.createElement("div");
            item.className = "progress-item";
            item.id = "prog-" + id;
            item.innerHTML = '<div class="progress-info"><span class="progress-name"></span><span class="progress-pct"></span></div>' +
                '<div class="progress-bar"><div class="progress-bar-fill"></div></div>';
            list.insertBefore(item, list.firstChild);
            transferItems.unshift({ id: id, el: item });
        }
        if (name) item.querySelector(".progress-name").textContent = name;
        var pct = Math.round((progress || 0) * 100);
        item.querySelector(".progress-pct").textContent = pct + "%";
        var fill = item.querySelector(".progress-bar-fill");
        fill.style.width = pct + "%";
        fill.className = "progress-bar-fill";
        if (status === "completed") {
            fill.classList.add("completed");
            item.querySelector(".progress-pct").textContent = "✓ 完成";
            item.classList.add("completed-item");
        } else if (status === "failed") {
            fill.classList.add("failed");
            item.querySelector(".progress-pct").textContent = "✗ 失败";
        }
        trimTransferHistory();
    }

    function trimTransferHistory() {
        var toggle = $("history-toggle");
        if (transferItems.length > MAX_VISIBLE) {
            show(toggle);
            for (var i = 0; i < transferItems.length; i++) {
                if (i >= MAX_VISIBLE) {
                    transferItems[i].el.classList.toggle("history-hidden", historyCollapsed);
                }
            }
            var hidden = transferItems.length - MAX_VISIBLE;
            toggle.textContent = historyCollapsed ? "查看历史 (" + hidden + ")" : "收起历史";
        } else {
            hide(toggle);
            for (var j = 0; j < transferItems.length; j++) {
                transferItems[j].el.classList.remove("history-hidden");
            }
        }
    }

    window.toggleHistory = function () {
        historyCollapsed = !historyCollapsed;
        trimTransferHistory();
    };

    // 连接中断时，将所有进行中的传输标记为"已中断"
    function markInProgressFailed() {
        var changed = false;
        for (var i = 0; i < transferItems.length; i++) {
            var el = transferItems[i].el;
            if (el.classList.contains("completed-item")) continue;
            var fill = el.querySelector(".progress-bar-fill");
            if (fill && fill.classList.contains("failed")) continue;
            // 还在进行中 — 标记为中断
            if (fill) { fill.classList.add("failed"); }
            var pctEl = el.querySelector(".progress-pct");
            if (pctEl) pctEl.textContent = "✗ 连接中断";
            el.classList.add("completed-item");
            changed = true;
        }
        if (changed) trimTransferHistory();
    }

    function trimReceivedHistory() {
        var toggle = $("received-history-toggle");
        if (!toggle) return;
        if (receivedItems.length > MAX_VISIBLE) {
            show(toggle);
            for (var i = 0; i < receivedItems.length; i++) {
                if (i >= MAX_VISIBLE) {
                    receivedItems[i].classList.toggle("history-hidden", receivedCollapsed);
                }
            }
            var hidden = receivedItems.length - MAX_VISIBLE;
            toggle.textContent = receivedCollapsed ? "查看历史 (" + hidden + ")" : "收起历史";
        } else {
            hide(toggle);
            for (var j = 0; j < receivedItems.length; j++) {
                receivedItems[j].classList.remove("history-hidden");
            }
        }
    }

    window.toggleReceivedHistory = function () {
        receivedCollapsed = !receivedCollapsed;
        trimReceivedHistory();
    };

    // ========== CLIPBOARD ==========
    window.copyToClipboard = function (btn) {
        var textEl = btn.closest(".received-item").querySelector(".received-text");
        var text = textEl ? textEl.getAttribute("data-text") || textEl.textContent : "";
        if (navigator.clipboard && navigator.clipboard.writeText) {
            navigator.clipboard.writeText(text).then(function () {
                btn.textContent = "已复制 ✓";
                setTimeout(function () { btn.textContent = "复制"; }, 1500);
            }).catch(function () { fallbackCopy(text, btn); });
        } else {
            fallbackCopy(text, btn);
        }
    };

    function fallbackCopy(text, btn) {
        var ta = document.createElement("textarea");
        ta.value = text; ta.style.position = "fixed"; ta.style.left = "-9999px";
        document.body.appendChild(ta); ta.select();
        try { document.execCommand("copy"); btn.textContent = "已复制 ✓"; }
        catch (e) { btn.textContent = "复制失败"; }
        document.body.removeChild(ta);
        setTimeout(function () { btn.textContent = "复制"; }, 1500);
    }

    // ========== HISTORY PERSISTENCE (localStorage + token 隔离) ==========
    // 使用 localStorage 替代 sessionStorage，关闭浏览器后重新扫码仍可恢复历史。
    // 以 session token 为 key 前缀，确保不同 session 的历史互不干扰。

    function getHistoryKey() {
        var token = XM.sessionToken || "";
        return token ? "xm_hist_" + token : "xm_transfer_history";
    }
    function getReceivedKey() {
        var token = XM.sessionToken || "";
        return token ? "xm_recv_" + token : "xm_received_history";
    }

    function saveTransferHistory() {
        try {
            var items = [];
            for (var i = 0; i < transferItems.length; i++) {
                var el = transferItems[i].el;
                var nameEl = el.querySelector(".progress-name");
                var pctEl = el.querySelector(".progress-pct");
                items.push({
                    id: transferItems[i].id,
                    name: nameEl ? nameEl.textContent : "",
                    pct: pctEl ? pctEl.textContent : "",
                    completed: el.classList.contains("completed-item")
                });
            }
            localStorage.setItem(getHistoryKey(), JSON.stringify(items));
        } catch(e) {}
    }

    function saveReceivedHistory() {
        try {
            var items = [];
            for (var i = 0; i < receivedItems.length; i++) {
                items.push(receivedItems[i].outerHTML);
            }
            localStorage.setItem(getReceivedKey(), JSON.stringify(items));
        } catch(e) {}
    }

    // 包装updateProgress，在完成时保存历史
    var _origUpdateProgress = updateProgress;
    updateProgress = function(id, name, progress, status) {
        _origUpdateProgress(id, name, progress, status);
        if (status === "completed" || status === "failed") {
            saveTransferHistory();
        }
    };

    function restoreHistory() {
        try {
            // 恢复传输进度历史
            var raw = localStorage.getItem(getHistoryKey());
            if (raw) {
                var items = JSON.parse(raw);
                if (items && items.length > 0) {
                    show($("progress-section"));
                    for (var i = items.length - 1; i >= 0; i--) {
                        var item = items[i];
                        _origUpdateProgress(item.id, item.name, item.completed ? 1 : 0,
                            item.completed ? "completed" : "failed");
                    }
                }
            }
            // 恢复已接收项目
            var rawR = localStorage.getItem(getReceivedKey());
            if (rawR) {
                var htmlItems = JSON.parse(rawR);
                if (htmlItems && htmlItems.length > 0) {
                    show($("received-section"));
                    var container = $("received-items");
                    for (var j = htmlItems.length - 1; j >= 0; j--) {
                        var div = document.createElement("div");
                        div.innerHTML = htmlItems[j];
                        var child = div.firstChild;
                        if (child) {
                            container.appendChild(child);
                            receivedItems.push(child);
                        }
                    }
                    trimReceivedHistory();
                }
            }
        } catch(e) { console.error("restore history error:", e); }
    }

    // Export to shared namespace
    XM.$ = $;
    XM.show = show;
    XM.hide = hide;
    XM.setStatus = setStatus;
    XM.isWeChat = isWeChat;
    XM.esc = esc;
    XM.fmtSize = fmtSize;
    XM.bufToBase64 = bufToBase64;
    XM.uint8ToBase64 = uint8ToBase64;
    XM.concatBytes = concatBytes;
    XM.randId = randId;
    XM.showError = showError;
    XM.updateProgress = updateProgress;
    XM.receivedItems = receivedItems;
    XM.trimReceivedHistory = trimReceivedHistory;
    XM.markInProgressFailed = markInProgressFailed;
    XM.saveReceivedHistory = saveReceivedHistory;
    XM.restoreHistory = restoreHistory;
})();
