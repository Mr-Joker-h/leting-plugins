/* Delivery status/test page for the Leting notification plugin. */
(function () {
  'use strict';

  var P = window.LetingPlugin;
  var els = {
    refresh: document.getElementById('refreshAll'),
    globalError: document.getElementById('globalError'),
    enabledBadge: document.getElementById('enabledBadge'),
    cfgChannel: document.getElementById('cfgChannel'),
    cfgToken: document.getElementById('cfgToken'),
    cfgChat: document.getElementById('cfgChat'),
    cfgApi: document.getElementById('cfgApi'),
    cfgMode: document.getElementById('cfgMode'),
    cfgProxy: document.getElementById('cfgProxy'),
    testTitle: document.getElementById('testTitleInput'),
    testContent: document.getElementById('testContentInput'),
    testBtn: document.getElementById('testBtn'),
    testResult: document.getElementById('testResult'),
    logsEmpty: document.getElementById('logsEmpty'),
    logsWrap: document.getElementById('logsWrap'),
    logsBody: document.getElementById('logsBody')
  };

  var STATUS_LABELS = { sent: '已发送', failed: '失败', skipped: '已跳过' };
  var AUDIENCE_LABELS = { user: '通知人', admin: '管理员' };

  function textOr(value, fallback) {
    var s = value === null || value === undefined ? '' : String(value).trim();
    return s || fallback;
  }

  function showError(msg) {
    if (!msg) {
      P.setHidden(els.globalError, true);
      els.globalError.textContent = '';
      return;
    }
    els.globalError.textContent = msg;
    P.setHidden(els.globalError, false);
  }

  function showTestResult(kind, msg) {
    if (!msg) {
      P.setHidden(els.testResult, true);
      els.testResult.textContent = '';
      els.testResult.className = 'lp-alert';
      return;
    }
    els.testResult.textContent = msg;
    els.testResult.className = 'lp-alert ' + (kind === 'error' ? 'lp-alert-error' : 'lp-alert-success');
    P.setHidden(els.testResult, false);
  }

  function channelLabel(channels, id) {
    for (var i = 0; i < (channels || []).length; i++) {
      if (channels[i].id === id) return channels[i].label + (channels[i].implemented ? '' : '（未实现）');
    }
    return textOr(id, '—');
  }

  function renderConfig(cfg, channels) {
    cfg = cfg || {};
    if (cfg.enabled) {
      els.enabledBadge.textContent = '已启用';
      els.enabledBadge.className = 'lp-chip lp-chip-ok';
    } else {
      els.enabledBadge.textContent = '已关闭';
      els.enabledBadge.className = 'lp-chip';
    }
    els.cfgChannel.textContent = channelLabel(channels, cfg.channel);
    if (cfg.telegramTokenSet) {
      els.cfgToken.textContent = '已配置（末 4 位 ' + textOr(cfg.telegramTokenLast4, '——') + '）';
    } else {
      els.cfgToken.textContent = '未配置';
    }
    els.cfgChat.textContent = textOr(cfg.telegramChatId, '未填写');
    els.cfgApi.textContent = textOr(cfg.telegramApiBase, '—');
    els.cfgMode.textContent = cfg.telegramParseMode === 'plain' ? '纯文本' : 'HTML';
    els.cfgProxy.textContent = cfg.proxyEnabled ? '已配置' : '未配置（跟随环境变量）';
  }

  function renderLogs(logs) {
    P.clear(els.logsBody);
    var list = Array.isArray(logs) ? logs : [];
    var hasLogs = list.length > 0;
    P.setHidden(els.logsEmpty, hasLogs);
    P.setHidden(els.logsWrap, !hasLogs);
    if (!hasLogs) return;

    list.forEach(function (entry) {
      var status = String(entry.status || '');
      var titleText = textOr(entry.title, '（无标题）');
      if (entry.kind) titleText += ' · ' + entry.kind;
      if (entry.test) titleText = '[测试] ' + titleText;
      var audience = entry.audience ? (AUDIENCE_LABELS[entry.audience] || entry.audience) : '—';
      var detail = '';
      if (entry.error) detail = entry.error;
      else if (entry.messageId) detail = 'message_id=' + entry.messageId;
      else detail = '—';
      var tr = P.el('tr', null, [
        P.el('td', { class: 'lp-nowrap', text: P.fmtTime(entry.time) }),
        P.el('td', { text: titleText }),
        P.el('td', { text: audience }),
        P.el('td', { text: textOr(entry.channel, '—') }),
        P.el('td', { class: 'lp-status-' + status, text: STATUS_LABELS[status] || textOr(status, '—') }),
        P.el('td', { class: 'lp-num', text: String(entry.attempts || 0) }),
        P.el('td', { class: 'lp-detail', text: detail })
      ]);
      els.logsBody.appendChild(tr);
    });
  }

  function loadStatus() {
    showError('');
    els.testBtn.disabled = true;
    return P.apiFetch('/notify/status?limit=100')
      .then(function (data) {
        renderConfig(data.config, data.channels);
        renderLogs(data.logs);
        els.testBtn.disabled = false;
      })
      .catch(function (err) {
        showError(err && err.message ? err.message : '加载推送记录失败');
        els.enabledBadge.textContent = '读取失败';
        els.enabledBadge.className = 'lp-chip lp-chip-err';
      });
  }

  function sendTest() {
    els.testBtn.disabled = true;
    showTestResult('', '');
    var body = {};
    var title = els.testTitle.value.trim();
    var content = els.testContent.value.trim();
    if (title) body.title = title;
    if (content) body.content = content;
    P.apiFetch('/notify/test', { method: 'POST', body: body })
      .then(function (data) {
        var suffix = data && data.messageId ? '（message_id=' + data.messageId + '）' : '';
        showTestResult('success', '测试消息已发送' + suffix);
        return loadStatus();
      })
      .catch(function (err) {
        showTestResult('error', err && err.message ? err.message : '测试消息发送失败');
      })
      .then(function () {
        els.testBtn.disabled = false;
      });
  }

  els.refresh.addEventListener('click', function () { loadStatus(); });
  els.testBtn.addEventListener('click', sendTest);
  loadStatus();
})();
