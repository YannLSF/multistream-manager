'use strict';

(function () {
  const API = '/api/source-live/links';
  const MAX_LINKS = 128;
  const REFRESH_INTERVAL = 10000;

  function validToken(token) {
    return typeof token === 'string' &&
      /^[A-Za-z0-9_-]{42}[AEIMQUYcgkosw048]$/.test(token);
  }

  function validSelection(selection) {
    return Boolean(
      selection &&
      typeof selection.source_id === 'string' &&
      selection.source_id.length > 0 &&
      Number.isInteger(selection.video_track) &&
      selection.video_track >= 0 &&
      Number.isInteger(selection.audio_track) &&
      selection.audio_track >= -1
    );
  }

  function validLink(link) {
    return Boolean(
      link &&
      validToken(link.token) &&
      validSelection(link.selection) &&
      typeof link.created_at === 'string' &&
      Number.isFinite(Date.parse(link.created_at))
    );
  }

  function normalizeLinks(data) {
    if (!Array.isArray(data) || data.length > MAX_LINKS) {
      throw new Error('Liste de liens invalide.');
    }

    const seen = new Set();

    for (const link of data) {
      if (!validLink(link) || seen.has(link.token)) {
        throw new Error('Liste de liens invalide.');
      }

      seen.add(link.token);
    }

    return data.slice().sort((a, b) =>
      Date.parse(b.created_at) - Date.parse(a.created_at) ||
      a.token.localeCompare(b.token)
    );
  }

  function publicURL(token, origin) {
    if (!validToken(token)) {
      throw new Error('Identifiant de lien invalide.');
    }

    const url = new URL('/live/' + token, origin);

    if (url.protocol !== 'http:' &&
        url.protocol !== 'https:') {
      throw new Error('Protocole non compatible.');
    }

    return url.href;
  }

  function describeLink(link, status) {
    const selection = link.selection;

    const sources = Array.isArray(status?.sources)
      ? status.sources : [];

    let source = sources.find(
      s => s.id === selection.source_id
    ) || null;

    if (!source && selection.source_id === 'primary') {
      source = {
        label: 'Twitch / Enhanced RTMP',
        state: status?.source || {},
        tracks: status?.tracks || []
      };
    }

    const tracks = Array.isArray(source?.tracks)
      ? source.tracks : [];

    const video = tracks.find(t =>
      t.codec_type === 'video' &&
      t.video_order === selection.video_track
    ) || null;

    const audio = tracks.find(t =>
      t.codec_type === 'audio' &&
      t.audio_order === selection.audio_track
    ) || null;

    const online = source?.state?.online === true;

    const ready = online &&
      !source?.state?.probe_error &&
      video?.codec_name?.toLowerCase() === 'h264' &&
      (
        selection.audio_track === -1 ||
        audio?.codec_name?.toLowerCase() === 'aac'
      );

    const videoParts = [
      'Vidéo ' + (selection.video_track + 1)
    ];

    if (video?.width > 0 && video?.height > 0) {
      videoParts.push(video.width + ' × ' + video.height);
    }

    if (video?.codec_name) {
      videoParts.push(video.codec_name.toUpperCase());
    }

    const audioParts = selection.audio_track === -1
      ? ['Sans audio']
      : ['Audio ' + (selection.audio_track + 1)];

    if (audio?.codec_name && selection.audio_track >= 0) {
      audioParts.push(audio.codec_name.toUpperCase());
    }

    return {
      label: source?.label || selection.source_id,
      online,
      ready,
      video,
      details: [
        videoParts.join(' · '),
        audioParts.join(' · ')
      ].join(' | '),
      availability: !online
        ? 'SOURCE HORS LIGNE'
        : ready
          ? 'SOURCE DISPONIBLE'
          : 'PISTES INDISPONIBLES'
    };
  }

  if (typeof module !== 'undefined' && module.exports) {
    module.exports = {
      validToken,
      validSelection,
      validLink,
      normalizeLinks,
      publicURL,
      describeLink
    };

    return;
  }

  const createButton = document.getElementById(
    'sourceLiveCreateLink'
  );

  const refreshButton = document.getElementById(
    'sourceLiveRefreshLinks'
  );

  const count = document.getElementById(
    'sourceLiveLinksCount'
  );

  const list = document.getElementById(
    'sourceLiveLinksList'
  );

  const message = document.getElementById(
    'sourceLiveLinksMessage'
  );

  const errorBox = document.getElementById(
    'sourceLiveLinksError'
  );

  let status = null;
  let links = [];
  let loaded = false;
  let busy = false;
  let lastRefresh = 0;
  let lastSignature = '';

  function setMessage(text) {
    message.textContent = text;
  }

  function setError(text) {
    errorBox.textContent = text || '';

    errorBox.classList.toggle(
      'hidden',
      !text
    );
  }

  function selection() {
    return window.SourceLivePanel?.getSelection() || null;
  }

  function syncButtons() {
    createButton.disabled =
      busy ||
      !loaded ||
      links.length >= MAX_LINKS ||
      !validSelection(selection());

    refreshButton.disabled = busy;

    for (const button of list.querySelectorAll(
      '[data-revoke-link]'
    )) {
      button.disabled = busy;
    }

    count.textContent =
      (loaded ? links.length : '—') + ' / ' + MAX_LINKS;
  }

  async function request(method, path, body) {
    const options = {
      method,
      credentials: 'same-origin',
      cache: 'no-store',
      redirect: 'error',
      headers: {
        'Accept': 'application/json'
      }
    };

    if (body !== undefined) {
      options.headers['Content-Type'] = 'application/json';
      options.body = JSON.stringify(body);
    }

    const response = await fetch(path, options);

    if (response.status === 401) {
      location.replace(
        '/login?next=' +
        encodeURIComponent(location.pathname + location.search)
      );

      throw new Error('Authentification requise.');
    }

    if (response.status === 204) {
      return null;
    }

    const data = await response.json().catch(() => null);

    if (!response.ok) {
      if (response.status === 503) {
        throw new Error('Stockage des liens indisponible.');
      }

      if (response.status === 409) {
        throw new Error(
          'Source ou pistes indisponibles. Vérifie la sélection.'
        );
      }

      if (response.status === 429) {
        throw new Error('Limite de liens atteinte.');
      }

      if (response.status === 404) {
        throw new Error('Ce lien n’existe plus.');
      }

      throw new Error('Erreur HTTP ' + response.status);
    }

    return data;
  }

  function node(tag, className, text) {
    const element = document.createElement(tag);

    if (className) {
      element.className = className;
    }

    if (text !== undefined) {
      element.textContent = text;
    }

    return element;
  }

  function button(label, className, handler) {
    const element = node(
      'button',
      className,
      label
    );

    element.type = 'button';

    element.addEventListener(
      'click',
      handler
    );

    return element;
  }

  async function copyLink(url, field) {
    try {
      if (navigator.clipboard?.writeText) {
        await navigator.clipboard.writeText(url);
        setMessage('Lien copié dans le presse-papiers.');
        return;
      }
    } catch (_) {
      // Clipboard access may be restricted by the browser.
    }

    // Manual fallback for plain HTTP or denied permissions.
    field.focus();
    field.select();

    try {
      field.setSelectionRange(0, field.value.length);
    } catch (_) {}

    setMessage(
      'Copie automatique indisponible. ' +
      'Le lien est sélectionné : utilise Ctrl+C.'
    );
  }

  function openLink(link) {
    const description = describeLink(link, status);

    const size = window.SourceLivePanel.popupDimensions(
      description.video,
      window.screen.availWidth,
      window.screen.availHeight
    );

    const features = [
      'popup=yes',
      'noopener',
      'noreferrer',
      'resizable=yes',
      'width=' + size.width,
      'height=' + size.height
    ].join(',');

    window.open(
      publicURL(link.token, location.origin),
      '_blank',
      features
    );
  }

  function linkCard(link, description) {
    const card = node(
      'article',
      'source-live-link'
    );

    const head = node(
      'div',
      'source-live-link-head'
    );

    const heading = node('div');

    heading.append(
      node(
        'div',
        'source-live-link-name',
        description.label
      ),
      node(
        'div',
        'source-live-link-details',
        description.details
      ),
      node(
        'div',
        'source-live-link-details',
        'Créé le ' +
        new Date(link.created_at).toLocaleString('fr-FR')
      )
    );

    const badge = node(
      'span',
      'badge ' + (description.ready ? 'live' : 'off'),
      description.availability
    );

    head.append(heading, badge);

    const url = publicURL(
      link.token,
      location.origin
    );

    const field = node(
      'input',
      'source-live-link-url'
    );

    field.type = 'text';
    field.readOnly = true;
    field.spellcheck = false;
    field.autocomplete = 'off';
    field.value = url;

    field.setAttribute(
      'aria-label',
      'URL publique de visualisation'
    );

    field.addEventListener(
      'click',
      () => field.select()
    );

    const actions = node(
      'div',
      'source-live-link-actions'
    );

    const copy = button(
      'Copier le lien',
      'small ghost',
      () => copyLink(url, field)
    );

    const open = button(
      '↗ Ouvrir',
      'small preview-btn',
      () => openLink(link)
    );

    const revoke = button(
      'Révoquer',
      'small danger',
      () => revokeLink(link)
    );

    revoke.dataset.revokeLink = '1';
    revoke.disabled = busy;

    actions.append(copy, open, revoke);

    card.append(
      head,
      field,
      actions
    );

    return card;
  }

  function renderLinks() {
    const descriptions = links.map(
      link => describeLink(link, status)
    );

    const signature = JSON.stringify({
      loaded,
      links,
      descriptions: descriptions.map(d => ({
        label: d.label,
        details: d.details,
        ready: d.ready,
        availability: d.availability
      }))
    });

    // Never rebuild unchanged cards on each dashboard refresh.
    if (signature === lastSignature) {
      syncButtons();
      return;
    }

    lastSignature = signature;

    const fragment = document.createDocumentFragment();

    if (!loaded) {
      fragment.append(
        node(
          'p',
          'muted small-text',
          'Liste des liens indisponible.'
        )
      );
    } else if (!links.length) {
      fragment.append(
        node(
          'p',
          'muted small-text',
          'Aucun lien public enregistré.'
        )
      );
    } else {
      for (let i = 0; i < links.length; i++) {
        fragment.append(
          linkCard(links[i], descriptions[i])
        );
      }
    }

    list.replaceChildren(fragment);

    syncButtons();
  }

  async function loadLinks() {
    lastRefresh = Date.now();

    const data = await request(
      'GET',
      API
    );

    links = normalizeLinks(data);
    loaded = true;

    renderLinks();
  }

  async function refreshLinks(manual = false) {
    if (busy) return;

    busy = true;
    syncButtons();

    try {
      await loadLinks();
      setError('');

      if (manual) {
        setMessage('Liste des liens actualisée.');
      }
    } catch (error) {
      setError(
        'Actualisation impossible : ' +
        error.message +
        (loaded ? ' La liste affichée peut être obsolète.' : '')
      );
    } finally {
      busy = false;

      renderLinks();
    }
  }

  async function createLink() {
    if (busy || !loaded ||
        links.length >= MAX_LINKS) return;

    const current = selection();

    if (!validSelection(current)) return;

    // Capture the exact selection before the asynchronous request.
    const payload = {
      source_id: current.source_id,
      video_track: current.video_track,
      audio_track: current.audio_track
    };

    busy = true;

    setError('');
    setMessage('Création du lien public…');
    syncButtons();

    try {
      const created = await request(
        'POST',
        API,
        payload
      );

      if (!validLink(created)) {
        throw new Error(
          'Réponse de création invalide. Actualise la liste.'
        );
      }

      links = normalizeLinks([
        ...links.filter(
          link => link.token !== created.token
        ),
        created
      ]);

      loaded = true;

      setMessage(
        'Lien public créé. Tu peux maintenant le copier ou l’ouvrir.'
      );

      renderLinks();

      try {
        await loadLinks();
      } catch (_) {
        setError(
          'Lien créé, mais la liste complète n’a pas pu être actualisée.'
        );
      }
    } catch (error) {
      setMessage('');
      setError(error.message);
    } finally {
      busy = false;

      renderLinks();
    }
  }

  async function revokeLink(link) {
    if (busy || !validLink(link)) return;

    const description = describeLink(link, status);

    const confirmed = window.confirm(
      'Révoquer ce lien public ?\n\n' +
      description.label + '\n' +
      description.details + '\n\n' +
      'Toutes les lectures utilisant ce lien seront interrompues. ' +
      'Cette opération est définitive.'
    );

    if (!confirmed) return;

    busy = true;

    setError('');
    setMessage('Révocation du lien…');
    syncButtons();

    try {
      await request(
        'DELETE',
        API + '/' + link.token
      );

      links = links.filter(
        item => item.token !== link.token
      );

      setMessage(
        'Lien révoqué. Les lectures associées ont été arrêtées.'
      );

      renderLinks();

      try {
        await loadLinks();
      } catch (_) {
        setError(
          'Lien révoqué, mais la liste complète n’a pas pu être actualisée.'
        );
      }
    } catch (error) {
      setMessage('');
      setError(error.message);
    } finally {
      busy = false;

      renderLinks();
    }
  }

  function update(nextStatus) {
    if (!createButton) return;

    status = nextStatus;

    renderLinks();

    if (!busy &&
        !document.hidden &&
        Date.now() - lastRefresh >= REFRESH_INTERVAL) {
      void refreshLinks();
    }
  }

  if (createButton) {
    createButton.addEventListener(
      'click',
      createLink
    );

    refreshButton.addEventListener(
      'click',
      () => refreshLinks(true)
    );

    document.addEventListener(
      'visibilitychange',
      () => {
        if (!document.hidden) {
          update(status);
        }
      }
    );
  }

  window.SourceLiveLinks = {
    update
  };
})();
