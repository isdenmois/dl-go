/* Extracted from index.html <script> block with event delegation */

let pollingInterval = null;
let currentDownloadingId = null;

// Initialize
document.addEventListener('DOMContentLoaded', init);

function init() {
    // Load config to render speed presets
    fetch('/api/config')
        .then(r => r.json())
        .then(cfg => {
            const presets = cfg.speed_presets && cfg.speed_presets.length > 0
                ? cfg.speed_presets
                : [3.0, 5.0, 8.0, 10.0];
            renderSpeedPresets(presets, cfg.speed_limit_mbps || 10);
        })
        .catch(e => console.error('Failed to load config:', e));

    // Event delegation for static buttons
    document.getElementById('addBtn').addEventListener('click', addUrls);
    document.querySelector('[data-action="pause"]').addEventListener('click', pauseCurrent);
    document.querySelector('[data-action="resume"]').addEventListener('click', resumeCurrent);
    document.querySelector('[data-action="clear-failed"]').addEventListener('click', clearFailed);

    // Event delegation for dynamic queue action buttons
    document.getElementById('queueContainer').addEventListener('click', (e) => {
        const btn = e.target.closest('button[data-action]');
        if (!btn) return;
        const action = btn.dataset.action;
        const id = btn.dataset.id;
        if (action === 'cancel') cancelTask(id);
        else if (action === 'pause') pauseTask(id);
        else if (action === 'resume') resumeTask(id);
        else if (action === 'retry') retryTask(id);
    });

    // Event delegation for speed preset buttons
    document.getElementById('speedPresets').addEventListener('click', (e) => {
        if (e.target.tagName !== 'BUTTON') return;
        const mbps = parseFloat(e.target.dataset.mbps);
        setSpeed(mbps);
        document.querySelectorAll('.speed-presets button').forEach(b => b.classList.remove('active'));
        e.target.classList.add('active');
    });

    // Start polling
    updateQueue();
    pollingInterval = setInterval(updateQueue, 1000);
}

// Add URLs from textarea
function addUrls() {
    const input = document.getElementById('urlInput').value;
    const urls = input.split('\n')
        .map(u => u.trim())
        .filter(u => u.startsWith('http://') || u.startsWith('https://'));

    if (urls.length === 0) {
        alert('No valid URLs found. Please enter http:// or https:// URLs.');
        return;
    }

    fetch('/api/urls', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ urls: urls })
    })
    .then(r => r.json())
    .then(data => {
        if (data.errors && data.errors.length > 0) {
            alert('Some URLs failed: ' + data.errors.join(', '));
        }
        if (data.added && data.added.length > 0) {
            document.getElementById('urlInput').value = '';
            updateQueue();
        }
    })
    .catch(e => alert('Error adding URLs: ' + e));
}

// Update queue display
function updateQueue() {
    fetch('/api/queue')
        .then(r => r.json())
        .then(tasks => {
            renderQueue(tasks);
            updateStats(tasks);
        })
        .catch(e => console.error('Polling error:', e));
}

// Render queue cards
function renderQueue(tasks) {
    const container = document.getElementById('queueContainer');
    container.innerHTML = '';

    // Track current downloading task
    currentDownloadingId = null;
    let totalSpeed = 0;

    tasks.forEach(task => {
        if (task.status === 'downloading') {
            currentDownloadingId = task.id;
            totalSpeed = task.speed || 0;
        }

        const card = document.createElement('div');
        card.className = 'task-card status-' + task.status;

        // Status class
        const statusClass = 'status-' + task.status;

        // Progress percentage
        let progress = 0;
        if (task.total_size > 0 && task.size > 0) {
            progress = (task.size / task.total_size) * 100;
        } else if (task.status === 'completed') {
            progress = 100;
        }

        // Size formatting
        const sizeStr = formatSize(task.size);
        const totalSizeStr = task.total_size > 0 ? formatSize(task.total_size) : '-';

        // Speed formatting
        const speedStr = task.speed > 0 ? task.speed.toFixed(2) + ' MB/s' : '-';

        // Actions
        let actions = '';
        if (task.status === 'pending') {
            actions = `<button data-action="cancel" data-id="${task.id}">Cancel</button>`;
        } else if (task.status === 'downloading') {
            actions = `<button data-action="pause" data-id="${task.id}">Pause</button>`;
        } else if (task.status === 'paused') {
            actions = `<button data-action="resume" data-id="${task.id}">Resume</button> <button data-action="cancel" data-id="${task.id}">Cancel</button>`;
        } else if (task.status === 'failed') {
            actions = `<button data-action="retry" data-id="${task.id}">Retry</button> <button data-action="cancel" data-id="${task.id}">Remove</button>`;
        } else if (task.status === 'completed') {
            actions = `<button data-action="cancel" data-id="${task.id}">Remove</button>`;
        }

        card.innerHTML = `
            <div class="task-header">
                <span class="status ${statusClass}">${task.status}</span>
                <span class="task-url" title="${task.url}">${task.url}</span>
            </div>
            <div class="task-progress">
                <div class="progress-bar">
                    <div class="progress-fill" style="width: ${progress}%"></div>
                </div>
                <span class="progress-text">${progress.toFixed(1)}%</span>
            </div>
            <div class="task-details">
                <span class="task-size">${sizeStr}${task.total_size > 0 ? ' / ' + totalSizeStr : ''}</span>
                <span class="task-speed">${speedStr}</span>
            </div>
            <div class="task-actions">${actions}</div>
        `;

        if (task.status === 'failed' && task.error) {
            const errDiv = document.createElement('div');
            errDiv.className = 'task-error';
            errDiv.textContent = 'Error: ' + task.error;
            card.appendChild(errDiv);
        }

        container.appendChild(card);
    });

    // Update current speed display
    document.getElementById('currentSpeed').textContent = 
        totalSpeed > 0 ? `Speed: ${totalSpeed.toFixed(2)} MB/s` : 'Speed: -';
}

// Update stats bar
function updateStats(tasks) {
    let pending = 0, downloading = 0, completed = 0, failed = 0, paused = 0;

    tasks.forEach(t => {
        if (t.status === 'pending') pending++;
        else if (t.status === 'downloading') downloading++;
        else if (t.status === 'completed') completed++;
        else if (t.status === 'failed') failed++;
        else if (t.status === 'paused') paused++;
    });

    document.getElementById('queueStats').textContent = 
        `${pending} queued, ${downloading} downloading, ${completed} completed, ${failed} failed${paused > 0 ? ', ' + paused + ' paused' : ''}`;
}

// Format size in human readable format
function formatSize(bytes) {
    if (bytes === 0) return '0 B';
    const units = ['B', 'KB', 'MB', 'GB', 'TB'];
    const i = Math.floor(Math.log(bytes) / Math.log(1024));
    return (bytes / Math.pow(1024, i)).toFixed(2) + ' ' + units[i];
}

// Speed presets
function renderSpeedPresets(presets, currentSpeed) {
    const container = document.getElementById('speedPresets');
    container.innerHTML = '';
    presets.forEach(mbps => {
        const btn = document.createElement('button');
        btn.textContent = mbps.toFixed(1);
        btn.dataset.mbps = mbps;
        if (Math.abs(mbps - currentSpeed) < 0.01) {
            btn.classList.add('active');
        }
        container.appendChild(btn);
    });
}

function setSpeed(mbps) {
    fetch('/api/speed', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ mbps: parseFloat(mbps) })
    })
    .catch(e => console.error('Failed to set speed:', e));
}

// Task actions
function pauseTask(id) {
    fetch('/api/pause', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ id: id })
    })
    .then(r => r.json())
    .then(() => updateQueue())
    .catch(e => alert('Failed to pause: ' + e));
}

function resumeTask(id) {
    fetch('/api/resume', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ id: id })
    })
    .then(r => r.json())
    .then(() => updateQueue())
    .catch(e => alert('Failed to resume: ' + e));
}

function retryTask(id) {
    return resumeTask(id); // Retry is resume for failed tasks
}

function cancelTask(id) {
    if (!confirm('Cancel this download?')) return;
    fetch(`/api/urls/${encodeURIComponent(id)}`, {
        method: 'DELETE'
    })
    .then(() => updateQueue())
    .catch(e => alert('Failed to cancel: ' + e));
}

function pauseCurrent() {
    if (currentDownloadingId) {
        pauseTask(currentDownloadingId);
    } else {
        alert('No download in progress');
    }
}

function resumeCurrent() {
    // Find first paused or pending task
    fetch('/api/queue')
        .then(r => r.json())
        .then(tasks => {
            const paused = tasks.find(t => t.status === 'paused');
            if (paused) {
                resumeTask(paused.id);
            } else {
                alert('No paused downloads found');
            }
        });
}

function clearFailed() {
    if (!confirm('Remove all failed downloads?')) return;
    fetch('/api/queue')
        .then(r => r.json())
        .then(tasks => {
            const failed = tasks.filter(t => t.status === 'failed');
            failed.forEach(t => {
                fetch(`/api/urls/${encodeURIComponent(t.id)}`, {
                    method: 'DELETE'
                });
            });
            updateQueue();
        });
}
