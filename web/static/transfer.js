// X Mover — 发送文件和文本
(function () {
    "use strict";

    var CHUNK_SIZE = 1024 * 1024; // 1MB — matches Go backend chunk size
    var $ = XM.$, show = XM.show, hide = XM.hide, esc = XM.esc, fmtSize = XM.fmtSize;
    var updateProgress = XM.updateProgress, randId = XM.randId;
    var uint8ToBase64 = XM.uint8ToBase64, bufToBase64 = XM.bufToBase64;
    var showError = XM.showError;

    var selectedFiles = [];

    // ========== PHONE SEND (via relay) ==========
    function relaySendFile(file) {
        return new Promise(function (resolve, reject) {
            var itemId = randId();
            var transferId = randId();
            var totalChunks = Math.ceil(file.size / CHUNK_SIZE) || 1;
            var mimeType = file.type || "application/octet-stream";
            var itemType = mimeType.indexOf("image/") === 0 ? "image" : "file";

            var meta = {
                messageType: "transfer_metadata", version: "1.0",
                transferId: transferId, timestamp: new Date().toISOString(),
                items: [{ id: itemId, type: itemType, name: file.name, size: file.size, mimeType: mimeType, chunks: totalChunks }]
            };
            var relayWs = XM.relayWs;
            relayWs.send(JSON.stringify(meta));
            updateProgress(itemId, file.name, 0, "sending");

            var idx = 0;
            function readAndSend() {
                if (idx >= totalChunks) {
                    updateProgress(itemId, file.name, 1, "completed");
                    resolve();
                    return;
                }
                var start = idx * CHUNK_SIZE;
                var end = Math.min(start + CHUNK_SIZE, file.size);
                var slice = file.slice(start, end);
                var reader = new FileReader();
                reader.onload = function () {
                    var chunk = new Uint8Array(reader.result);
                    XM.relayWs.send(JSON.stringify({
                        messageType: "chunk", transferId: transferId,
                        itemId: itemId, chunkIndex: idx, totalChunks: totalChunks,
                        data: uint8ToBase64(chunk)
                    }));
                    idx++;
                    updateProgress(itemId, file.name, idx / totalChunks, "sending");
                    setTimeout(readAndSend, 0);
                };
                reader.onerror = function () { reject(reader.error); };
                reader.readAsArrayBuffer(slice);
            }
            readAndSend();
        });
    }

    function relaySendText(text) {
        var itemId = randId();
        var transferId = randId();
        var encoded = new TextEncoder().encode(text);
        var b64 = uint8ToBase64(encoded);
        var meta = {
            messageType: "transfer_metadata", version: "1.0",
            transferId: transferId, timestamp: new Date().toISOString(),
            items: [{ id: itemId, type: "text", name: "text_message.txt", size: encoded.length, mimeType: "text/plain", chunks: 1 }]
        };
        XM.relayWs.send(JSON.stringify(meta));
        XM.relayWs.send(JSON.stringify({
            messageType: "chunk", transferId: transferId,
            itemId: itemId, chunkIndex: 0, totalChunks: 1, data: b64
        }));
        updateProgress(itemId, "文本消息", 1, "completed");
    }

    // ========== DESKTOP CHUNKED SEND ==========
    // 进度由 Go 后端报告（反映实际 relay 转发进度），前端不自行更新进度。
    // 前端只负责把 chunk 喂给后端，使用 chunk_ack 做流控避免内存堆积。
    function desktopSendFile(file) {
        return new Promise(function (resolve, reject) {
            var itemId = randId();
            updateProgress(itemId, file.name, 0, "sending");
            var totalChunks = Math.ceil(file.size / CHUNK_SIZE) || 1;
            var mimeType = file.type || "application/octet-stream";

            // 注册 ack 回调 — 后端转发完一个 chunk 后通知前端发下一个
            XM._sendAckCallbacks = XM._sendAckCallbacks || {};
            var idx = 0;
            var MAX_INFLIGHT = 4; // 允许同时在途的 chunk 数量（类似 TCP 窗口）
            var inflight = 0;
            var allRead = false;

            function sendNextChunk() {
                while (inflight < MAX_INFLIGHT && idx < totalChunks) {
                    (function (chunkIdx) {
                        var start = chunkIdx * CHUNK_SIZE;
                        var end = Math.min(start + CHUNK_SIZE, file.size);
                        var slice = file.slice(start, end);
                        var reader = new FileReader();
                        reader.onload = function () {
                            var b64 = bufToBase64(reader.result);
                            XM.wsSend({
                                type: "send_file_chunk",
                                itemId: itemId, chunkIndex: chunkIdx, data: b64
                            });
                        };
                        reader.onerror = function () { reject(reader.error); };
                        reader.readAsArrayBuffer(slice);
                    })(idx);
                    idx++;
                    inflight++;
                }
                if (idx >= totalChunks) allRead = true;
            }

            // 每收到一个 chunk_ack，减少 inflight 并尝试发送更多
            XM._sendAckCallbacks[itemId] = function () {
                inflight--;
                if (allRead && inflight <= 0) {
                    delete XM._sendAckCallbacks[itemId];
                    XM.wsSend({ type: "send_file_end", itemId: itemId });
                    resolve();
                    return;
                }
                sendNextChunk();
            };

            XM.wsSend({
                type: "send_file_meta",
                itemId: itemId, name: file.name, size: file.size,
                mimeType: mimeType, totalChunks: totalChunks
            });

            // 发送第一个 chunk（meta 发完后立即开始）
            sendNextChunk();
        });
    }

    // ========== FILE SELECTION UI ==========
    function addFiles(fileList) {
        for (var i = 0; i < fileList.length; i++) selectedFiles.push(fileList[i]);
        renderFileList();
    }

    function renderFileList() {
        var ul = $("file-items"), container = $("file-list");
        if (!selectedFiles.length) { hide(container); return; }
        show(container);
        ul.innerHTML = "";
        for (var i = 0; i < selectedFiles.length; i++) {
            var li = document.createElement("li");
            li.innerHTML = '<span class="file-name">' + esc(selectedFiles[i].name) + '</span>' +
                '<span class="file-size">' + fmtSize(selectedFiles[i].size) + '</span>' +
                '<button class="file-remove" data-idx="' + i + '">&times;</button>';
            ul.appendChild(li);
        }
        ul.querySelectorAll(".file-remove").forEach(function (btn) {
            btn.onclick = function () { removeFile(parseInt(this.getAttribute("data-idx"))); };
        });
    }

    function removeFile(idx) { selectedFiles.splice(idx, 1); renderFileList(); }

    window.clearFiles = function () { selectedFiles = []; renderFileList(); };

    window.handleDragOver = function (e) {
        e.preventDefault(); e.stopPropagation();
        e.currentTarget.classList.add("dragover");
    };
    window.handleDragLeave = function (e) {
        e.preventDefault(); e.stopPropagation();
        e.currentTarget.classList.remove("dragover");
    };
    window.handleDrop = function (e) {
        e.preventDefault(); e.stopPropagation();
        e.currentTarget.classList.remove("dragover");
        if (e.dataTransfer && e.dataTransfer.files.length > 0) addFiles(e.dataTransfer.files);
    };
    window.handleFileSelect = function (e) {
        if (e.target.files && e.target.files.length > 0) { addFiles(e.target.files); e.target.value = ""; }
    };

    window.sendFiles = function () {
        if (!selectedFiles.length) return;
        var files = selectedFiles.slice();
        selectedFiles = [];
        renderFileList();

        if (XM.isJoinMode && XM.relayWs && XM.relayWs.readyState === WebSocket.OPEN) {
            var chain = Promise.resolve();
            files.forEach(function (f) {
                chain = chain.then(function () { return relaySendFile(f); });
            });
            chain.catch(function (err) { showError("发送失败: " + err.message); });
        } else if (!XM.isJoinMode && XM.ws && XM.ws.readyState === WebSocket.OPEN) {
            var chain2 = Promise.resolve();
            files.forEach(function (f) {
                chain2 = chain2.then(function () { return desktopSendFile(f); });
            });
            chain2.catch(function (err) { showError("发送失败: " + err.message); });
        }
    };

    window.sendText = function () {
        var input = $("text-input");
        var text = (input.value || "").trim();
        if (!text) return;
        input.value = "";
        if (XM.isJoinMode && XM.relayWs && XM.relayWs.readyState === WebSocket.OPEN) {
            relaySendText(text);
        } else if (!XM.isJoinMode && XM.ws && XM.ws.readyState === WebSocket.OPEN) {
            XM.wsSend({ type: "send_text", text: text });
        }
    };
})();
