// X Mover — 接收文件和文本
(function () {
    "use strict";

    var $ = XM.$, show = XM.show, esc = XM.esc, fmtSize = XM.fmtSize;
    var isWeChat = XM.isWeChat, updateProgress = XM.updateProgress;

    // ========== STREAMING RECEIVE (desktop mode — chunks from Go backend) ==========
    var rxBlobParts = {}; // itemId -> [Blob parts]
    var rxItemMeta = {};  // itemId -> {type, name, size, mimeType}

    function onItemStart(item) {
        if (!item) return;
        rxBlobParts[item.id] = [];
        rxItemMeta[item.id] = {
            type: item.type, name: item.name,
            size: item.size, mimeType: item.mimeType || "application/octet-stream"
        };
        updateProgress(item.id, item.name, 0, "receiving");
    }

    function onItemChunk(msg) {
        if (!msg.itemId) return;
        var bin = atob(msg.data);
        var bytes = new Uint8Array(bin.length);
        for (var i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
        if (!rxBlobParts[msg.itemId]) rxBlobParts[msg.itemId] = [];
        rxBlobParts[msg.itemId].push(new Blob([bytes]));
        updateProgress(msg.itemId, msg.itemName, msg.progress, "receiving");
    }

    function onItemDone(msg) {
        if (!msg.itemId) return;
        var meta = rxItemMeta[msg.itemId] || {};
        var item = msg.item || {
            id: msg.itemId, type: meta.type || "file",
            name: meta.name || msg.itemId, size: meta.size || 0,
            mimeType: meta.mimeType || "application/octet-stream"
        };
        var parts = rxBlobParts[msg.itemId] || [];

        if (item.type === "text" && parts.length > 0) {
            var textBlob = new Blob(parts);
            var reader = new FileReader();
            reader.onload = function () {
                addReceivedItemFromBlob(item, null, reader.result);
            };
            reader.readAsText(textBlob);
        } else {
            var blob = new Blob(parts, { type: item.mimeType || "application/octet-stream" });
            addReceivedItemFromBlob(item, blob, null);
        }

        delete rxBlobParts[msg.itemId];
        delete rxItemMeta[msg.itemId];
        updateProgress(msg.itemId, item.name, 1, "completed");
    }

    // ========== RELAY RECEIVE (phone mode) ==========
    var rxNames = {}, rxTypes = {}, rxChunks = {}, rxMimes = {};

    function handleRelayMsg(raw) {
        if (raw.messageType === "transfer_metadata") {
            var items = raw.items || [];
            for (var i = 0; i < items.length; i++) {
                rxNames[items[i].id] = items[i].name;
                rxTypes[items[i].id] = items[i].type;
                rxMimes[items[i].id] = items[i].mimeType || "application/octet-stream";
                rxChunks[items[i].id] = [];
                updateProgress(items[i].id, items[i].name, 0, "receiving");
            }
        } else if (raw.messageType === "chunk") {
            onRelayChunk(raw);
        }
    }

    function onRelayChunk(c) {
        var total = c.totalChunks || 1;
        var name = rxNames[c.itemId] || c.itemId;
        updateProgress(c.itemId, name, (c.chunkIndex + 1) / total, "receiving");
        var bin = atob(c.data);
        var bytes = new Uint8Array(bin.length);
        for (var i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
        if (!rxChunks[c.itemId]) rxChunks[c.itemId] = [];
        rxChunks[c.itemId].push(new Blob([bytes]));
        var relayWs = XM.relayWs;
        if (relayWs && relayWs.readyState === WebSocket.OPEN) {
            relayWs.send(JSON.stringify({
                messageType: "chunk_ack", transferId: c.transferId,
                itemId: c.itemId, chunkIndex: c.chunkIndex, status: "ok"
            }));
        }
        if (c.chunkIndex === total - 1) {
            var mime = rxMimes[c.itemId] || "application/octet-stream";
            var itemType = rxTypes[c.itemId] || "file";
            var item = {
                id: c.itemId, type: itemType,
                name: name, size: 0, mimeType: mime
            };
            var parts = rxChunks[c.itemId];
            if (itemType === "text") {
                var textBlob = new Blob(parts);
                var reader = new FileReader();
                reader.onload = function () {
                    addReceivedItemFromBlob(item, null, reader.result);
                };
                reader.readAsText(textBlob);
            } else {
                var blob = new Blob(parts, { type: mime });
                item.size = blob.size;
                addReceivedItemFromBlob(item, blob, null);
            }
            delete rxChunks[c.itemId]; delete rxNames[c.itemId];
            delete rxTypes[c.itemId]; delete rxMimes[c.itemId];
        }
    }

    // ========== RECEIVED ITEMS DISPLAY ==========
    function addReceivedItemFromBlob(item, blob, textContent) {
        if (!item) return;
        show($("received-section"));
        var container = $("received-items");
        updateProgress(item.id, item.name, 1, "completed");

        var div = document.createElement("div");
        div.className = "received-item";

        if (item.type === "text") {
            var text = textContent || "";
            div.innerHTML = '<div class="received-item-header"><span class="received-icon">📝</span>' +
                '<span class="received-name">' + esc(item.name || "文本消息") + '</span></div>' +
                '<div class="received-text">' + esc(text) + '</div>' +
                '<div class="received-actions"><button class="btn btn-primary btn-sm" onclick="copyToClipboard(this)">复制</button></div>';
            div.querySelector(".received-text").setAttribute("data-text", text);
        } else {
            var icon = item.type === "image" ? "🖼️" : "📄";
            div.innerHTML = '<div class="received-item-header"><span class="received-icon">' + icon + '</span>' +
                '<span class="received-name">' + esc(item.name) + '</span>' +
                '<span class="received-size">' + fmtSize(blob ? blob.size : (item.size || 0)) + '</span></div>' +
                '<div class="received-actions"></div>';
            var actions = div.querySelector(".received-actions");
            if (isWeChat() && blob) {
                actions.innerHTML = '<span class="wechat-tip">正在准备下载链接...</span>';
                uploadBlobForDownload(item, blob, actions);
            } else if (blob) {
                var url = URL.createObjectURL(blob);
                actions.innerHTML = '<a class="btn btn-primary btn-sm" href="' + url + '" download="' + esc(item.name) + '">下载</a>';
            }
        }
        if (container.firstChild) container.insertBefore(div, container.firstChild);
        else container.appendChild(div);
        XM.receivedItems.unshift(div);
        XM.trimReceivedHistory();
        if (XM.saveReceivedHistory) XM.saveReceivedHistory();
    }

    // Legacy addReceivedItem for backward compatibility (base64 data)
    function addReceivedItem(item, data) {
        if (!item) return;
        show($("received-section"));
        var container = $("received-items");
        updateProgress(item.id, item.name, 1, "completed");

        var div = document.createElement("div");
        div.className = "received-item";

        if (item.type === "text") {
            var textContent = "";
            if (typeof data === "string" && data.length > 0) {
                try {
                    var decoded = atob(data);
                    textContent = new TextDecoder().decode(new Uint8Array(Array.from(decoded).map(function(c){return c.charCodeAt(0);})));
                } catch(e) { textContent = data; }
            } else if (data instanceof Uint8Array) {
                textContent = new TextDecoder().decode(data);
            }
            div.innerHTML = '<div class="received-item-header"><span class="received-icon">📝</span>' +
                '<span class="received-name">' + esc(item.name || "文本消息") + '</span></div>' +
                '<div class="received-text">' + esc(textContent) + '</div>' +
                '<div class="received-actions"><button class="btn btn-primary btn-sm" onclick="copyToClipboard(this)">复制</button></div>';
            div.querySelector(".received-text").setAttribute("data-text", textContent);
        } else {
            var icon = item.type === "image" ? "🖼️" : "📄";
            div.innerHTML = '<div class="received-item-header"><span class="received-icon">' + icon + '</span>' +
                '<span class="received-name">' + esc(item.name) + '</span>' +
                '<span class="received-size">' + fmtSize(item.size || 0) + '</span></div>' +
                '<div class="received-actions"></div>';
            var actions = div.querySelector(".received-actions");
            if (isWeChat()) {
                actions.innerHTML = '<span class="wechat-tip">正在准备下载链接...</span>';
                uploadToRelayForDownload(item, data, actions);
            } else {
                var bytes = toUint8(data);
                var blob = new Blob([bytes], { type: item.mimeType || "application/octet-stream" });
                var url = URL.createObjectURL(blob);
                actions.innerHTML = '<a class="btn btn-primary btn-sm" href="' + url + '" download="' + esc(item.name) + '">下载</a>';
            }
        }
        if (container.firstChild) container.insertBefore(div, container.firstChild);
        else container.appendChild(div);
        XM.receivedItems.unshift(div);
        XM.trimReceivedHistory();
        if (XM.saveReceivedHistory) XM.saveReceivedHistory();
    }

    function toUint8(data) {
        if (data instanceof Uint8Array) return data;
        if (typeof data === "string") {
            var bin = atob(data);
            var bytes = new Uint8Array(bin.length);
            for (var i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
            return bytes;
        }
        return new Uint8Array(0);
    }

    function uploadBlobForDownload(item, blob, actionsEl) {
        var formData = new FormData();
        formData.append("file", blob, item.name);
        var loc = window.location;
        var uploadURL = loc.protocol + "//" + loc.host + loc.pathname.replace(/\/$/, "") + "/upload";
        var xhr = new XMLHttpRequest();
        xhr.open("POST", uploadURL, true);
        xhr.onload = function () {
            if (xhr.status === 200) {
                try {
                    var resp = JSON.parse(xhr.responseText);
                    var downloadURL = loc.protocol + "//" + loc.host + loc.pathname.replace(/\/$/, "") + "/download/" + resp.id + "/" + encodeURIComponent(item.name);
                    actionsEl.innerHTML = '<a class="btn btn-primary btn-sm" href="' + downloadURL + '">下载文件</a>';
                } catch(e) { actionsEl.innerHTML = '<span class="wechat-tip">上传失败</span>'; }
            } else { actionsEl.innerHTML = '<span class="wechat-tip">上传失败 (' + xhr.status + ')</span>'; }
        };
        xhr.onerror = function () { actionsEl.innerHTML = '<span class="wechat-tip">网络错误</span>'; };
        xhr.send(formData);
    }

    function uploadToRelayForDownload(item, data, actionsEl) {
        var bytes = toUint8(data);
        var blob = new Blob([bytes], { type: item.mimeType || "application/octet-stream" });
        uploadBlobForDownload(item, blob, actionsEl);
    }

    // 连接中断时清理进行中的接收状态
    function clearPendingReceives() {
        // Desktop mode (streaming)
        for (var id in rxBlobParts) {
            delete rxBlobParts[id];
            delete rxItemMeta[id];
        }
        // Phone mode (relay)
        for (var rid in rxChunks) {
            delete rxChunks[rid];
            delete rxNames[rid];
            delete rxTypes[rid];
            delete rxMimes[rid];
        }
    }

    // Export
    XM.onItemStart = onItemStart;
    XM.onItemChunk = onItemChunk;
    XM.onItemDone = onItemDone;
    XM.handleRelayMsg = handleRelayMsg;
    XM.addReceivedItem = addReceivedItem;
    XM.addReceivedItemFromBlob = addReceivedItemFromBlob;
    XM.clearPendingReceives = clearPendingReceives;
})();
