// X Mover Web UI — 万能互传 (入口 + 连接管理 + 消息路由)
// 支持断线自动重连，QR码固定不变
(function () {
    "use strict";

    var $ = XM.$, show = XM.show, hide = XM.hide, setStatus = XM.setStatus;
    var updateProgress = XM.updateProgress, showError = XM.showError;

    XM.ws = null;
    XM.relayWs = null;
    XM.isJoinMode = false;

    // 保存QR码数据，刷新后可以重新显示
    var savedQRImage = null;

    function getQueryParam(name) {
        var params = window.location.search.substring(1).split("&");
        for (var i = 0; i < params.length; i++) {
            var pair = params[i].split("=");
            if (decodeURIComponent(pair[0]) === name) return decodeURIComponent(pair[1] || "");
        }
        var hash = window.location.hash;
        if (hash && hash.indexOf("#join=") === 0) return hash.substring(6);
        return null;
    }

    var joinToken = getQueryParam("join");
    if (joinToken) {
        XM.isJoinMode = true;
        XM.sessionToken = joinToken;
        // 保存token到localStorage，关闭浏览器后重新扫码仍可自动重连
        try { localStorage.setItem("xm_join_token_" + joinToken, joinToken); } catch(e) {}
        try { sessionStorage.setItem("xm_join_token", joinToken); } catch(e) {}
        initJoinMode(joinToken);
    } else {
        // 检查是否有之前的join token（页面刷新场景）
        var savedToken = null;
        try { savedToken = sessionStorage.getItem("xm_join_token"); } catch(e) {}
        if (savedToken && window.location.pathname !== "/") {
            // 手机端刷新 — 自动重连
            XM.isJoinMode = true;
            XM.sessionToken = savedToken;
            initJoinMode(savedToken);
        } else {
            initDesktopMode();
        }
    }

    // 恢复历史记录
    XM.restoreHistory();

    // ========== DESKTOP MODE ==========
    function initDesktopMode() {
        setStatus("connecting", "连接中...");
        var loc = window.location;
        var proto = loc.protocol === "https:" ? "wss:" : "ws:";
        var ws = new WebSocket(proto + "//" + loc.host + "/ws");
        XM.ws = ws;
        ws.onopen = function () {
            setStatus("connected", "等待扫码配对...");
            wsSend({ type: "set_mode", mode: "disposable" });
            wsSend({ type: "create_session" });
        };
        ws.onmessage = function (evt) { handleDesktopMsg(JSON.parse(evt.data)); };
        ws.onclose = function () {
            setStatus("disconnected", "连接断开，正在重连...");
            setTimeout(initDesktopMode, 2000);
        };
        ws.onerror = function () { setStatus("disconnected", "连接错误"); };
    }

    function wsSend(msg) {
        if (XM.ws && XM.ws.readyState === WebSocket.OPEN) XM.ws.send(JSON.stringify(msg));
    }
    XM.wsSend = wsSend;

    // 连接中断时清理进行中的发送和接收状态
    function clearPendingTransfers() {
        // 清理桌面端发送的 ack 回调
        if (XM._sendAckCallbacks) {
            XM._sendAckCallbacks = {};
        }
        // 清理接收端的中间状态
        if (XM.clearPendingReceives) XM.clearPendingReceives();
    }

    function handleDesktopMsg(msg) {
        switch (msg.type) {
            case "session_created":
                savedQRImage = msg.qrImage;
                // 从 QR URL 中提取 token 用于历史记录隔离
                if (msg.qrData) {
                    var m = msg.qrData.match(/[?#]join=([^&#]+)/);
                    if (m) XM.sessionToken = m[1];
                }
                showQRCode(msg.qrData, msg.qrImage);
                break;
            case "peer_connected": onPaired(); break;
            case "transfer_progress": updateProgress(msg.itemId || msg.transferId, msg.itemName, msg.progress, msg.status); break;
            case "transfer_complete": updateProgress(msg.itemId || msg.transferId, null, 1, "completed"); break;
            case "chunk_ack":
                // 流控：后端确认 chunk 已转发到 relay，触发前端发送下一个
                if (XM._sendAckCallbacks && msg.itemId && XM._sendAckCallbacks[msg.itemId]) {
                    XM._sendAckCallbacks[msg.itemId]();
                }
                break;
            case "item_received": XM.addReceivedItem(msg.item, msg.data); break;
            case "item_start": XM.onItemStart(msg.item); break;
            case "item_chunk": XM.onItemChunk(msg); break;
            case "item_done": XM.onItemDone(msg); break;
            case "error": showError(msg.message); break;
            case "status":
                if (msg.state === "reconnecting") {
                    setStatus("connecting", msg.text || "重新连接中...");
                    clearPendingTransfers();
                    XM.markInProgressFailed();
                    // 显示QR码，但保留传输区域
                    show($("qr-section"));
                } else if (msg.state === "disconnected") {
                    setStatus("disconnected", msg.text || "已断开");
                    clearPendingTransfers();
                    XM.markInProgressFailed();
                    show($("qr-section"));
                } else {
                    setStatus(msg.state || "connected", msg.text || "");
                }
                break;
        }
    }

    function showQRCode(data, qrImage) {
        var display = $("qr-display");
        display.innerHTML = "";
        if (qrImage) {
            var img = document.createElement("img");
            img.alt = "扫描此二维码"; img.src = qrImage;
            display.appendChild(img);
        }
    }

    function onPaired() {
        setStatus("connected", "已配对 ✓");
        hide($("qr-section")); show($("transfer-section"));
    }

    // ========== JOIN MODE (phone) ==========
    var relayReconnectTimer = null;

    function initJoinMode(token) {
        hide($("qr-section")); show($("transfer-section"));
        setStatus("connecting", "正在连接...");
        var loc = window.location;
        var wsProto = loc.protocol === "https:" ? "wss:" : "ws:";
        var pathname = loc.pathname.replace(/\/$/, "");
        var relayWSURL = wsProto + "//" + loc.host + pathname + "/session/" + token;
        var relayWs = new WebSocket(relayWSURL);
        XM.relayWs = relayWs;
        relayWs.onopen = function () {
            setStatus("connected", "已配对 ✓");
            relayWs.send(JSON.stringify({ messageType: "peer_hello" }));
        };
        relayWs.onmessage = function (evt) {
            try { XM.handleRelayMsg(JSON.parse(evt.data)); } catch(e) { console.error(e); }
        };
        relayWs.onclose = function () {
            setStatus("connecting", "连接断开，正在重连...");
            if (XM.clearPendingReceives) XM.clearPendingReceives();
            XM.markInProgressFailed();
            // 自动重连
            if (relayReconnectTimer) clearTimeout(relayReconnectTimer);
            relayReconnectTimer = setTimeout(function () {
                initJoinMode(token);
            }, 2000);
        };
        relayWs.onerror = function () {
            setStatus("disconnected", "连接错误");
        };
    }

    // ========== SESSION CONTROL ==========
    window.closeSession = function () {
        if (XM.isJoinMode) {
            // 清除保存的token
            try { sessionStorage.removeItem("xm_join_token"); } catch(e) {}
            // 清除该 session 的历史记录
            if (XM.sessionToken) {
                try {
                    localStorage.removeItem("xm_hist_" + XM.sessionToken);
                    localStorage.removeItem("xm_recv_" + XM.sessionToken);
                    localStorage.removeItem("xm_join_token_" + XM.sessionToken);
                } catch(e) {}
            }
            if (relayReconnectTimer) { clearTimeout(relayReconnectTimer); relayReconnectTimer = null; }
            if (XM.relayWs) { XM.relayWs.onclose = null; XM.relayWs.close(); XM.relayWs = null; }
            setStatus("disconnected", "已断开");
        } else {
            wsSend({ type: "close_session" });
        }
    };

    // Enter key sends text
    var textInput = $("text-input");
    if (textInput) {
        textInput.addEventListener("keydown", function (e) {
            if (e.key === "Enter" && !e.shiftKey) {
                e.preventDefault();
                window.sendText();
            }
        });
    }
})();
