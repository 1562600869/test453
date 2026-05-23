const API = {
    async request(url, options = {}) {
        const response = await fetch(url, {
            headers: { 'Content-Type': 'application/json', ...options.headers },
            ...options
        });
        const data = await response.json();
        if (!response.ok) {
            throw new Error(data.error || '请求失败');
        }
        return data;
    },

    getDecks: () => API.request('/api/decks'),
    createDeck: (name) => API.request('/api/decks', { method: 'POST', body: JSON.stringify({ name }) }),
    deleteDeck: (id) => API.request(`/api/decks/${id}`, { method: 'DELETE' }),

    getCards: (deckId) => API.request(`/api/cards${deckId ? `?deck_id=${deckId}` : ''}`),
    createCard: (card) => API.request('/api/cards', { method: 'POST', body: JSON.stringify(card) }),
    updateCard: (id, card) => API.request(`/api/cards/${id}`, { method: 'PUT', body: JSON.stringify(card) }),
    deleteCard: (id) => API.request(`/api/cards/${id}`, { method: 'DELETE' }),

    getDueCards: (deckId) => API.request(`/api/cards/due${deckId ? `?deck_id=${deckId}` : ''}`),
    reviewCard: (id, score) => API.request(`/api/cards/${id}/review`, { method: 'POST', body: JSON.stringify({ score }) }),

    importCSV: (file, deckId) => {
        const formData = new FormData();
        formData.append('file', file);
        return fetch(`/api/import${deckId ? `?deck_id=${deckId}` : ''}`, {
            method: 'POST',
            body: formData
        }).then(r => r.json());
    },

    getStats: () => API.request('/api/stats')
};

let state = {
    decks: [],
    cards: [],
    dueCards: [],
    currentCardIndex: 0,
    isFlipped: false,
    practiceDeckId: '',
    filterDeckId: '',
    searchText: ''
};

function $(id) { return document.getElementById(id); }

function escapeHtml(text) {
    const div = document.createElement('div');
    div.textContent = text;
    return div.innerHTML;
}

function renderTags(tags) {
    if (!tags) return '';
    return tags.split(',').filter(t => t.trim()).map(t => 
        `<span class="tag">${escapeHtml(t.trim())}</span>`
    ).join('');
}

async function loadDecks() {
    state.decks = await API.getDecks();
    updateDeckSelectors();
    renderDeckList();
}

function updateDeckSelectors() {
    const options = state.decks.map(d => 
        `<option value="${d.id}">${escapeHtml(d.name)} (${d.card_count})</option>`
    ).join('');

    $('practice-deck').innerHTML = '<option value="">全部卡组</option>' + options;
    $('card-deck').innerHTML = options;
    $('filter-deck').innerHTML = '<option value="">全部卡组</option>' + options;
    $('import-deck').innerHTML = options;
    $('edit-deck').innerHTML = options;
}

function renderDeckList() {
    $('deck-list').innerHTML = state.decks.map(d => `
        <div class="deck-item">
            <div class="deck-info">
                <h4>${escapeHtml(d.name)}</h4>
                <p>${d.card_count} 张词卡</p>
            </div>
            ${d.id !== 0 ? `
            <div class="deck-actions">
                <button class="btn btn-delete btn-sm" onclick="deleteDeck(${d.id})">删除</button>
            </div>` : ''}
        </div>
    `).join('');
}

async function deleteDeck(id) {
    if (!confirm('确定要删除这个卡组吗？卡组内的词卡将移至默认卡组。')) return;
    await API.deleteDeck(id);
    await loadDecks();
    await loadCards();
}

async function loadCards() {
    state.cards = await API.getCards(state.filterDeckId);
    renderCardList();
}

function renderCardList() {
    const search = state.searchText.toLowerCase();
    const filtered = state.cards.filter(c => 
        !search || 
        c.front.toLowerCase().includes(search) || 
        c.back.toLowerCase().includes(search) ||
        (c.tags && c.tags.toLowerCase().includes(search))
    );

    const deckMap = Object.fromEntries(state.decks.map(d => [d.id, d.name]));

    $('card-list').innerHTML = filtered.map(c => `
        <div class="card-item">
            <div class="card-item-header">
                <div class="card-item-front">${escapeHtml(c.front)}</div>
                <div style="color: #718096; font-size: 12px; margin-left: 12px;">
                    ${deckMap[c.deck_id] || '默认卡组'} · 间隔 ${c.interval}天 · EF ${c.ef.toFixed(2)}
                </div>
            </div>
            <div class="card-item-back">${escapeHtml(c.back)}</div>
            <div class="card-item-meta">
                <div class="card-item-tags">
                    ${c.tags ? c.tags.split(',').filter(t => t.trim()).map(t => 
                        `<span class="card-tag">${escapeHtml(t.trim())}</span>`
                    ).join('') : ''}
                </div>
                <div class="card-item-actions">
                    <button class="btn btn-edit btn-sm" onclick="openEditModal(${c.id})">编辑</button>
                    <button class="btn btn-delete btn-sm" onclick="deleteCard(${c.id})">删除</button>
                </div>
            </div>
        </div>
    `).join('') || '<p style="text-align: center; color: #718096; padding: 40px;">暂无词卡</p>';
}

async function deleteCard(id) {
    if (!confirm('确定要删除这张词卡吗？')) return;
    await API.deleteCard(id);
    await loadCards();
    await loadDecks();
    await updateStats();
}

function openEditModal(id) {
    const card = state.cards.find(c => c.id === id);
    if (!card) return;

    $('edit-card-id').value = card.id;
    $('edit-front').value = card.front;
    $('edit-back').value = card.back;
    $('edit-tags').value = card.tags || '';
    $('edit-deck').value = card.deck_id;
    $('edit-modal').classList.remove('hidden');
}

function closeEditModal() {
    $('edit-modal').classList.add('hidden');
}

async function saveEdit() {
    const id = parseInt($('edit-card-id').value);
    const card = {
        front: $('edit-front').value.trim(),
        back: $('edit-back').value.trim(),
        tags: $('edit-tags').value.trim(),
        deck_id: parseInt($('edit-deck').value)
    };

    if (!card.front || !card.back) {
        alert('正面和背面不能为空');
        return;
    }

    await API.updateCard(id, card);
    closeEditModal();
    await loadCards();
    await loadDecks();
}

async function updateStats() {
    const stats = await API.getStats();
    
    $('due-today').textContent = stats.due_today;
    $('today-reviews').textContent = stats.today_reviews;
    $('streak-days').textContent = stats.streak_days + '天';
    $('memorized').textContent = stats.memorized_cards;

    $('stat-today').textContent = stats.today_reviews;
    $('stat-total').textContent = stats.total_reviews;
    $('stat-memorized').textContent = stats.memorized_cards;
    $('stat-streak').textContent = stats.streak_days;
    $('stat-cards').textContent = stats.total_cards;
    $('stat-due').textContent = stats.due_today;

    const percent = stats.total_cards > 0 ? Math.round((stats.memorized_cards / stats.total_cards) * 100) : 0;
    $('memory-progress').style.width = percent + '%';
    $('memory-percent').textContent = percent + '%';
}

async function startPractice() {
    state.practiceDeckId = $('practice-deck').value;
    state.dueCards = await API.getDueCards(state.practiceDeckId);
    state.currentCardIndex = 0;
    state.isFlipped = false;

    if (state.dueCards.length === 0) {
        showCompleteArea();
        return;
    }

    $('practice-area').classList.remove('hidden');
    $('complete-area').classList.add('hidden');
    updatePracticeProgress();
    showCurrentCard();
}

function showCurrentCard() {
    if (state.currentCardIndex >= state.dueCards.length) {
        showCompleteArea();
        return;
    }

    const card = state.dueCards[state.currentCardIndex];
    $('card-front').textContent = card.front;
    $('card-back').textContent = card.back;
    $('card-tags').innerHTML = renderTags(card.tags);
    $('card-tags-back').innerHTML = renderTags(card.tags);
    
    state.isFlipped = false;
    $('flashcard').classList.remove('flipped');
    $('rating-area').classList.add('hidden');
    $('flip-btn').classList.remove('hidden');
}

function flipCard() {
    if (state.isFlipped) return;
    state.isFlipped = true;
    $('flashcard').classList.add('flipped');
    $('rating-area').classList.remove('hidden');
    $('flip-btn').classList.add('hidden');
}

async function rateCard(score) {
    const card = state.dueCards[state.currentCardIndex];
    await API.reviewCard(card.id, score);
    
    state.currentCardIndex++;
    updatePracticeProgress();
    showCurrentCard();
    updateStats();
}

function updatePracticeProgress() {
    $('progress-current').textContent = state.currentCardIndex;
    $('progress-total').textContent = state.dueCards.length;
}

function showCompleteArea() {
    $('practice-area').classList.add('hidden');
    $('complete-area').classList.remove('hidden');
    updateStats();
}

function switchView(view) {
    document.querySelectorAll('.nav-btn').forEach(btn => {
        btn.classList.toggle('active', btn.dataset.view === view);
    });
    document.querySelectorAll('.view').forEach(v => {
        v.classList.toggle('active', v.id === `${view}-view`);
    });

    if (view === 'stats') {
        updateStats();
    }
}

function switchTab(tab) {
    document.querySelectorAll('.tab-btn').forEach(btn => {
        btn.classList.toggle('active', btn.dataset.tab === tab);
    });
    document.querySelectorAll('.tab-content').forEach(c => {
        c.classList.toggle('active', c.id === `${tab}-tab`);
    });

    if (tab === 'cards' && state.cards.length === 0) {
        loadCards();
    }
}

document.addEventListener('DOMContentLoaded', async () => {
    await loadDecks();
    await loadCards();
    await updateStats();

    document.querySelectorAll('.nav-btn').forEach(btn => {
        btn.addEventListener('click', () => switchView(btn.dataset.view));
    });

    document.querySelectorAll('.tab-btn').forEach(btn => {
        btn.addEventListener('click', () => switchTab(btn.dataset.tab));
    });

    $('add-deck').addEventListener('click', async () => {
        const name = $('new-deck-name').value.trim();
        if (!name) {
            alert('请输入卡组名称');
            return;
        }
        await API.createDeck(name);
        $('new-deck-name').value = '';
        await loadDecks();
    });

    $('add-card').addEventListener('click', async () => {
        const card = {
            front: $('card-front').value.trim(),
            back: $('card-back').value.trim(),
            tags: $('card-tags').value.trim(),
            deck_id: parseInt($('card-deck').value)
        };

        if (!card.front || !card.back) {
            alert('正面和背面不能为空');
            return;
        }

        await API.createCard(card);
        $('card-front').value = '';
        $('card-back').value = '';
        $('card-tags').value = '';
        await loadCards();
        await loadDecks();
        await updateStats();
    });

    $('filter-deck').addEventListener('change', async (e) => {
        state.filterDeckId = e.target.value;
        await loadCards();
    });

    $('filter-search').addEventListener('input', (e) => {
        state.searchText = e.target.value;
        renderCardList();
    });

    $('start-practice').addEventListener('click', startPractice);
    $('continue-practice').addEventListener('click', startPractice);

    $('flip-btn').addEventListener('click', flipCard);
    $('flashcard').addEventListener('click', flipCard);

    document.querySelectorAll('.btn-rating').forEach(btn => {
        btn.addEventListener('click', () => rateCard(parseInt(btn.dataset.score)));
    });

    $('do-import').addEventListener('click', async () => {
        const file = $('import-file').files[0];
        if (!file) {
            alert('请选择CSV文件');
            return;
        }
        const deckId = $('import-deck').value;
        const result = await API.importCSV(file, deckId);
        $('import-result').textContent = `成功导入 ${result.imported} 张词卡`;
        $('import-result').classList.add('show');
        $('import-file').value = '';
        await loadCards();
        await loadDecks();
        await updateStats();
        setTimeout(() => $('import-result').classList.remove('show'), 3000);
    });

    $('cancel-edit').addEventListener('click', closeEditModal);
    $('save-edit').addEventListener('click', saveEdit);
    $('edit-modal').addEventListener('click', (e) => {
        if (e.target.id === 'edit-modal') closeEditModal();
    });

    document.addEventListener('keydown', (e) => {
        if ($('practice-view').classList.contains('active') && 
            !$('practice-area').classList.contains('hidden')) {
            
            if (e.code === 'Space') {
                e.preventDefault();
                if (!state.isFlipped) {
                    flipCard();
                }
            } else if (e.key >= '1' && e.key <= '5' && state.isFlipped) {
                rateCard(parseInt(e.key));
            }
        }
    });

    $('new-deck-name').addEventListener('keydown', (e) => {
        if (e.key === 'Enter') $('add-deck').click();
    });
});
