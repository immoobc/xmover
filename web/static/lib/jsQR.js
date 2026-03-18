/**
 * jsQR - QR Code scanner from image data.
 * Minimal implementation for X Mover.
 * API: jsQR(imageData, width, height) => {data: string} | null
 *
 * This is a simplified QR decoder that handles the most common QR code formats.
 * For production use, replace with the full jsQR library from:
 * https://github.com/cozmo/jsQR
 */
var jsQR = (function() {
    "use strict";

    // Binarize image data using adaptive threshold
    function binarize(data, width, height) {
        var gray = new Uint8Array(width * height);
        for (var i = 0; i < width * height; i++) {
            var idx = i * 4;
            gray[i] = Math.round(data[idx] * 0.299 + data[idx+1] * 0.587 + data[idx+2] * 0.114);
        }

        var binary = new Uint8Array(width * height);
        var blockSize = Math.max(Math.floor(Math.min(width, height) / 8), 8);

        for (var y = 0; y < height; y++) {
            for (var x = 0; x < width; x++) {
                // Local mean threshold
                var sum = 0, count = 0;
                var x0 = Math.max(0, x - blockSize);
                var x1 = Math.min(width - 1, x + blockSize);
                var y0 = Math.max(0, y - blockSize);
                var y1 = Math.min(height - 1, y + blockSize);
                // Sample corners and center for speed
                var samples = [
                    [y0, x0], [y0, x1], [y1, x0], [y1, x1], [y, x],
                    [y0, x], [y1, x], [y, x0], [y, x1]
                ];
                for (var s = 0; s < samples.length; s++) {
                    sum += gray[samples[s][0] * width + samples[s][1]];
                    count++;
                }
                var mean = sum / count;
                binary[y * width + x] = gray[y * width + x] < mean - 10 ? 1 : 0;
            }
        }
        return binary;
    }

    // Find finder patterns (the three squares in corners)
    function findFinderPatterns(binary, width, height) {
        var patterns = [];

        for (var y = 0; y < height; y += 3) {
            var runLengths = [];
            var currentColor = binary[y * width];
            var runLen = 0;
            var runStarts = [];

            for (var x = 0; x < width; x++) {
                var pixel = binary[y * width + x];
                if (pixel === currentColor) {
                    runLen++;
                } else {
                    runStarts.push(x - runLen);
                    runLengths.push(runLen);
                    currentColor = pixel;
                    runLen = 1;

                    // Check for 1:1:3:1:1 pattern (finder pattern signature)
                    if (runLengths.length >= 5) {
                        var idx = runLengths.length - 5;
                        var r = [runLengths[idx], runLengths[idx+1], runLengths[idx+2], runLengths[idx+3], runLengths[idx+4]];
                        var total = r[0] + r[1] + r[2] + r[3] + r[4];
                        if (total >= 7) {
                            var unit = total / 7;
                            var tolerance = unit * 0.7;
                            if (Math.abs(r[0] - unit) < tolerance &&
                                Math.abs(r[1] - unit) < tolerance &&
                                Math.abs(r[2] - 3 * unit) < tolerance &&
                                Math.abs(r[3] - unit) < tolerance &&
                                Math.abs(r[4] - unit) < tolerance) {
                                var cx = runStarts[idx] + Math.floor(total / 2);
                                patterns.push({x: cx, y: y, size: total});
                            }
                        }
                    }
                }
            }
            runStarts.push(width - runLen);
            runLengths.push(runLen);
        }

        // Cluster nearby patterns
        var clusters = [];
        for (var i = 0; i < patterns.length; i++) {
            var merged = false;
            for (var j = 0; j < clusters.length; j++) {
                var dx = patterns[i].x - clusters[j].x;
                var dy = patterns[i].y - clusters[j].y;
                if (Math.sqrt(dx*dx + dy*dy) < patterns[i].size) {
                    clusters[j].x = (clusters[j].x + patterns[i].x) / 2;
                    clusters[j].y = (clusters[j].y + patterns[i].y) / 2;
                    clusters[j].size = (clusters[j].size + patterns[i].size) / 2;
                    clusters[j].count++;
                    merged = true;
                    break;
                }
            }
            if (!merged) {
                clusters.push({x: patterns[i].x, y: patterns[i].y, size: patterns[i].size, count: 1});
            }
        }

        // Filter: need at least 3 hits to be a real finder pattern
        clusters = clusters.filter(function(c) { return c.count >= 2; });
        clusters.sort(function(a, b) { return b.count - a.count; });

        return clusters.slice(0, 3);
    }

    // Simple perspective transform and data extraction
    // This is a very simplified version - for production use the full jsQR library
    function extractData(binary, width, finders) {
        if (finders.length < 3) return null;

        // Sort finders: top-left, top-right, bottom-left
        finders.sort(function(a, b) { return a.y - b.y; });
        var topTwo = finders.slice(0, 2).sort(function(a, b) { return a.x - b.x; });
        var topLeft = topTwo[0];
        var topRight = topTwo[1];
        var bottomLeft = finders[2];

        // Estimate module size
        var moduleSize = (topLeft.size + topRight.size + bottomLeft.size) / (3 * 7);
        if (moduleSize < 1) return null;

        // Estimate QR version from distance between finders
        var dist = Math.sqrt(Math.pow(topRight.x - topLeft.x, 2) + Math.pow(topRight.y - topLeft.y, 2));
        var modules = Math.round(dist / moduleSize) + 7;
        var version = Math.round((modules - 17) / 4);
        if (version < 1) version = 1;
        if (version > 10) version = 10;
        var size = 17 + version * 4;

        // Sample the QR code grid
        var grid = [];
        var startX = topLeft.x - 3 * moduleSize;
        var startY = topLeft.y - 3 * moduleSize;

        for (var r = 0; r < size; r++) {
            grid[r] = [];
            for (var c = 0; c < size; c++) {
                var sx = Math.round(startX + (c + 0.5) * moduleSize);
                var sy = Math.round(startY + (r + 0.5) * moduleSize);
                if (sx < 0 || sx >= width || sy < 0 || sy >= Math.floor(binary.length / width)) {
                    grid[r][c] = 0;
                } else {
                    grid[r][c] = binary[sy * width + sx];
                }
            }
        }

        return decodeGrid(grid, size, version);
    }

    function decodeGrid(grid, size, version) {
        // Read format info
        var formatBits = 0;
        var formatPositions = [
            [8,0],[8,1],[8,2],[8,3],[8,4],[8,5],[8,7],[8,8],[7,8],[5,8],[4,8],[3,8],[2,8],[1,8],[0,8]
        ];
        for (var i = 0; i < 15; i++) {
            var pos = formatPositions[i];
            if (pos[0] < size && pos[1] < size) {
                formatBits = (formatBits << 1) | grid[pos[0]][pos[1]];
            }
        }

        // XOR with mask pattern 101010000010010
        formatBits ^= 0x5412;
        var maskPattern = (formatBits >> 10) & 7;

        // Unmask data
        var maskFn;
        switch(maskPattern) {
            case 0: maskFn = function(r,c){return (r+c)%2===0;}; break;
            case 1: maskFn = function(r,c){return r%2===0;}; break;
            case 2: maskFn = function(r,c){return c%3===0;}; break;
            case 3: maskFn = function(r,c){return (r+c)%3===0;}; break;
            case 4: maskFn = function(r,c){return (Math.floor(r/2)+Math.floor(c/3))%2===0;}; break;
            case 5: maskFn = function(r,c){return (r*c)%2+(r*c)%3===0;}; break;
            case 6: maskFn = function(r,c){return ((r*c)%2+(r*c)%3)%2===0;}; break;
            default: maskFn = function(r,c){return ((r+c)%2+(r*c)%3)%2===0;}; break;
        }

        // Build reserved map
        var reserved = buildReservedMap(size, version);

        // Read data bits
        var bits = [];
        var upward = true;
        for (var col = size - 1; col >= 1; col -= 2) {
            if (col === 6) col = 5;
            for (var cnt = 0; cnt < size; cnt++) {
                var row = upward ? size - 1 - cnt : cnt;
                for (var dc = 0; dc >= -1; dc--) {
                    var c = col + dc;
                    if (c < 0 || c >= size) continue;
                    if (reserved[row][c]) continue;
                    var bit = grid[row][c];
                    if (maskFn(row, c)) bit ^= 1;
                    bits.push(bit);
                }
            }
            upward = !upward;
        }

        // Decode bits
        return decodeBits(bits, version);
    }

    function buildReservedMap(size, version) {
        var reserved = [];
        for (var i = 0; i < size; i++) {
            reserved[i] = new Array(size).fill(false);
        }

        // Finder patterns + separators
        for (var r = 0; r < 9; r++) {
            for (var c = 0; c < 9; c++) {
                if (r < size && c < size) reserved[r][c] = true;
            }
        }
        for (var r = 0; r < 9; r++) {
            for (var c = size - 8; c < size; c++) {
                if (r < size && c >= 0) reserved[r][c] = true;
            }
        }
        for (var r = size - 8; r < size; r++) {
            for (var c = 0; c < 9; c++) {
                if (r >= 0 && c < size) reserved[r][c] = true;
            }
        }

        // Timing patterns
        for (var i = 8; i < size - 8; i++) {
            reserved[6][i] = true;
            reserved[i][6] = true;
        }

        // Dark module
        if (size - 8 >= 0) reserved[size - 8][8] = true;

        // Alignment patterns
        var alignPos = [
            null, [], [6,18], [6,22], [6,26], [6,30], [6,34],
            [6,22,38], [6,24,42], [6,26,46], [6,28,50]
        ];
        var pos = alignPos[version] || [];
        for (var i = 0; i < pos.length; i++) {
            for (var j = 0; j < pos.length; j++) {
                var r = pos[i], c = pos[j];
                if (reserved[r] && reserved[r][c]) continue;
                for (var dr = -2; dr <= 2; dr++) {
                    for (var dc = -2; dc <= 2; dc++) {
                        var rr = r + dr, cc = c + dc;
                        if (rr >= 0 && rr < size && cc >= 0 && cc < size) {
                            reserved[rr][cc] = true;
                        }
                    }
                }
            }
        }

        return reserved;
    }

    function decodeBits(bits, version) {
        var idx = 0;
        function readBits(n) {
            var val = 0;
            for (var i = 0; i < n; i++) {
                val = (val << 1) | (bits[idx++] || 0);
            }
            return val;
        }

        var result = "";
        var maxIdx = bits.length;

        while (idx < maxIdx - 4) {
            var mode = readBits(4);
            if (mode === 0) break; // Terminator

            if (mode === 4) {
                // Byte mode
                var countBits = version <= 9 ? 8 : 16;
                var count = readBits(countBits);
                if (count === 0 || idx + count * 8 > maxIdx) break;
                var bytes = [];
                for (var i = 0; i < count; i++) {
                    bytes.push(readBits(8));
                }
                // Try UTF-8 decode
                try {
                    result += decodeUTF8(bytes);
                } catch(e) {
                    for (var i = 0; i < bytes.length; i++) {
                        result += String.fromCharCode(bytes[i]);
                    }
                }
            } else if (mode === 2) {
                // Alphanumeric mode
                var countBits = version <= 9 ? 9 : 11;
                var count = readBits(countBits);
                var charset = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ $%*+-./:";
                for (var i = 0; i < Math.floor(count / 2); i++) {
                    var val = readBits(11);
                    result += charset[Math.floor(val / 45)] + charset[val % 45];
                }
                if (count % 2 === 1) {
                    result += charset[readBits(6)];
                }
            } else if (mode === 1) {
                // Numeric mode
                var countBits = version <= 9 ? 10 : 12;
                var count = readBits(countBits);
                for (var i = 0; i < Math.floor(count / 3); i++) {
                    var val = readBits(10);
                    result += String(val).padStart(3, "0");
                }
                var rem = count % 3;
                if (rem === 2) result += String(readBits(7)).padStart(2, "0");
                else if (rem === 1) result += String(readBits(4));
            } else {
                break; // Unknown mode
            }
        }

        return result || null;
    }

    function decodeUTF8(bytes) {
        var str = "";
        var i = 0;
        while (i < bytes.length) {
            var b = bytes[i];
            if (b < 0x80) {
                str += String.fromCharCode(b);
                i++;
            } else if (b < 0xe0) {
                str += String.fromCharCode(((b & 0x1f) << 6) | (bytes[i+1] & 0x3f));
                i += 2;
            } else if (b < 0xf0) {
                str += String.fromCharCode(((b & 0x0f) << 12) | ((bytes[i+1] & 0x3f) << 6) | (bytes[i+2] & 0x3f));
                i += 3;
            } else {
                i += 4; // skip 4-byte sequences
            }
        }
        return str;
    }

    return function jsQR(imageData, width, height) {
        try {
            var binary = binarize(imageData, width, height);
            var finders = findFinderPatterns(binary, width, height);
            if (finders.length < 3) return null;
            var data = extractData(binary, width, finders);
            if (data) return {data: data};
            return null;
        } catch(e) {
            return null;
        }
    };
})();
