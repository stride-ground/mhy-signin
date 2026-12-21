/* 米游社签到验证码恢复页：一次性 bootstrap 兑换 + Geetest v3 真人验证。
   安全边界：本页面不接触 Cookie/SToken 等账号凭据，不进入正常 WebUI。 */
(function () {
  'use strict';

  var statusLine = document.getElementById('statusLine');
  var actionBox = document.getElementById('actionBox');
  var captchaBox = document.getElementById('captchaBox');
  var accountBox = document.getElementById('accountBox');

  var recoveryId = (function () {
    var m = window.location.pathname.match(/^\/recover\/(\d+)/);
    return m ? m[1] : null;
  })();

  var bootstrapKey = (function () {
    var hash = window.location.hash || '';
    var m = hash.match(/#k=([A-Za-z0-9_\-]+)/);
    return m ? m[1] : '';
  })();

  var csrfToken = window.sessionStorage.getItem('recover_csrf_' + recoveryId) || '';
  var pollTimer = null;
  var captchaRendered = false;
  var captchaGeneration = 0;
  var exchangeInFlight = false;

  function apiBase() {
    return '/recover/api/' + recoveryId;
  }

  function setStatus(html) {
    statusLine.innerHTML = html;
  }

  function clearActions() {
    actionBox.innerHTML = '';
  }

  function addButton(label, primary, onClick) {
    var btn = document.createElement('button');
    btn.textContent = label;
    if (!primary) {
      btn.className = 'secondary';
    }
    btn.addEventListener('click', onClick);
    actionBox.appendChild(btn);
    return btn;
  }

  function saveCSRF(token) {
    csrfToken = token;
    try {
      window.sessionStorage.setItem('recover_csrf_' + recoveryId, token);
    } catch (e) { /* sessionStorage 不可用时仅内存保存 */ }
  }

  function postJSON(action, body) {
    return fetch(apiBase() + '/' + action, {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        'X-CSRF-Token': csrfToken
      },
      body: JSON.stringify(body || {}),
      credentials: 'same-origin'
    }).then(function (resp) {
      return resp.json().then(function (data) {
        return { status: resp.status, data: data };
      });
    });
  }

  function fetchState(needCSRF) {
    var url = apiBase() + '/status';
    if (needCSRF) {
      url += '?need_csrf=1';
    }
    return fetch(url, { credentials: 'same-origin' }).then(function (resp) {
      return resp.json();
    });
  }

  function stopPolling() {
    if (pollTimer) {
      clearTimeout(pollTimer);
      pollTimer = null;
    }
  }

  function schedulePoll(ms) {
    stopPolling();
    pollTimer = setTimeout(function () {
      refresh(false);
    }, ms || 2500);
  }

  function esc(text) {
    return String(text == null ? '' : text).replace(/[&<>"']/g, function (c) {
      return { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c];
    });
  }

  function renderAccount(state) {
    if (state.account && state.account.display_name) {
      accountBox.classList.remove('hidden');
      accountBox.textContent = '账号：' + state.account.display_name +
        (state.account.masked_uid ? '（' + state.account.masked_uid + '）' : '');
    }
  }

  function resendUI(message) {
    clearActions();
    addButton('重新发送恢复邮件', false, function () {
      setStatus('正在重新发送…');
      postJSON('resend', {}).then(function (res) {
        if (res.status === 429) {
          setStatus(esc(res.data.detail || '重发过于频繁，请稍后再试'));
        } else {
          setStatus('如果该恢复链接仍然有效，新的恢复邮件将发送到账号注册邮箱，可能需要几分钟到达，请查收。注意：10 分钟内只能重发一次。');
        }
        clearActions();
      }).catch(function () {
        setStatus('网络错误，请稍后再试。');
      });
    });
    if (message) {
      setStatus(message);
    }
  }

  function renderTerminal(state) {
    stopPolling();
    captchaBox.innerHTML = '';
    captchaRendered = false;
    clearActions();
    if (state.state === 'success') {
      var confirmText = state.result_status === 'write_confirmed' ? '已确认签到写入' : '签到请求已被接受';
      setStatus('<span class="recover-success">恢复成功：' + esc(confirmText) + '。</span>本次米游社社区签到已完成，可以关闭本页面。');
      return;
    }
    var detail = state.detail || '';
    if (state.state === 'expired') {
      setStatus('<span class="recover-fail">链接或会话已过期。</span>' + (detail ? esc(detail) : ''));
      resendUI();
      return;
    }
    if (state.state === 'failed') {
      setStatus('<span class="recover-fail">恢复未能完成。</span>' + (detail ? esc(detail) : '请使用官方米游社 App 手动完成一次社区签到验证。'));
      if ((state.resend_count || 0) < 3) {
        resendUI();
      }
      return;
    }
    if (state.state === 'superseded') {
      setStatus('<span class="recover-fail">本次恢复链接已被取代。</span>系统已为该账号发送了更新的验证码恢复邮件，请使用最新邮件中的链接完成验证；本链接不能再使用。');
      return;
    }
    setStatus('恢复链接已失效。');
    resendUI();
  }

  function renderCaptchaFailure() {
    captchaRendered = false;
    captchaBox.innerHTML = '';
    setStatus('验证码组件加载失败。请点击「刷新验证码」重试；多次失败请刷新本页面。');
    clearActions();
    addButton('刷新验证码', true, function () {
      startRecovery();
    });
  }

  function renderCaptchaLoading() {
    captchaBox.innerHTML = '<div class="captcha-loading"><span class="recover-spinner"></span>验证码组件加载中，请稍候…' +
      '<div class="captcha-loading-sub">首次加载极验组件可能需要几秒钟，请耐心等待，不要关闭或刷新页面。</div></div>';
  }

  function renderChallenge(state) {
    if (!state.challenge) {
      captchaBox.innerHTML = '';
      captchaRendered = false;
      clearActions();
      setStatus('需要刷新验证码后才能继续。');
      addButton('刷新验证码', true, function () {
        startRecovery();
      });
      if (state.detail) {
        setStatus(esc(state.detail) + '<br>需要刷新验证码后才能继续。');
      }
      return;
    }
    if (state.challenge.version !== 'v3') {
      setStatus('当前验证码形态暂不支持，请使用官方米游社 App 手动完成一次社区签到验证。');
      return;
    }
    clearActions();
    setStatus('请在下方完成人机验证；完成后会自动提交，无需其他操作。');
    if (captchaRendered) {
      return;
    }
    captchaRendered = true;
    captchaGeneration += 1;
    var generation = captchaGeneration;
    var widgetAppended = false;
    function failIfCurrent() {
      if (generation === captchaGeneration && captchaRendered) {
        renderCaptchaFailure();
      }
    }
    renderCaptchaLoading();
    loadGeetest(function () {
      if (generation !== captchaGeneration || !captchaRendered) {
        return;
      }
      if (!window.initGeetest) {
        renderCaptchaFailure();
        return;
      }
      try {
        window.initGeetest({
          gt: state.challenge.gt,
          challenge: state.challenge.challenge,
          new_captcha: !!state.challenge.new_captcha,
          product: 'popup',
          offline: false,
          https: true,
          width: '100%',
          onError: failIfCurrent
        }, function (captchaObj) {
          if (generation !== captchaGeneration || !captchaRendered) {
            return;
          }
          try {
            captchaBox.innerHTML = '';
            captchaObj.appendTo(captchaBox);
            widgetAppended = true;
            if (captchaObj.onError) {
              captchaObj.onError(failIfCurrent);
            }
            captchaObj.onSuccess(function () {
              var validate = captchaObj.getValidate();
              if (!validate || !validate.geetest_validate || generation !== captchaGeneration) {
                return;
              }
              captchaRendered = false;
              captchaBox.innerHTML = '';
              submitResolution({
                version: 'v3',
                geetest_challenge: validate.geetest_challenge,
                geetest_validate: validate.geetest_validate,
                geetest_seccode: validate.geetest_seccode
              });
            });
          } catch (e) {
            failIfCurrent();
          }
        });
      } catch (e) {
        failIfCurrent();
      }
    });
    setTimeout(function () {
      if (generation === captchaGeneration && captchaRendered && (!widgetAppended || captchaBox.children.length === 0)) {
        renderCaptchaFailure();
      }
    }, 15000);
  }

  var geetestLoading = false;
  var geetestCallbacks = [];
  function loadGeetest(cb) {
    if (window.initGeetest) {
      cb();
      return;
    }
    geetestCallbacks.push(cb);
    if (geetestLoading) {
      return;
    }
    geetestLoading = true;
    var script = document.createElement('script');
    var loadSettled = false;
    script.src = 'https://static.geetest.com/static/js/gt.0.5.0.js';
    script.async = true;
    function finishLoad() {
      if (loadSettled) {
        return;
      }
      loadSettled = true;
      window.clearTimeout(loadTimeout);
      geetestLoading = false;
      var cbs = geetestCallbacks.slice();
      geetestCallbacks = [];
      cbs.forEach(function (fn) { fn(); });
    }
    function abortLoad() {
      if (script.parentNode) {
        script.parentNode.removeChild(script);
      }
      finishLoad();
    }
    script.onload = finishLoad;
    script.onerror = abortLoad;
    var loadTimeout = window.setTimeout(abortLoad, 12000);
    document.head.appendChild(script);
  }

  function renderState(state) {
    if (!state.authenticated) {
      renderUnauthenticated();
      return;
    }
    renderAccount(state);
    if (state.state === 'success' || state.state === 'failed' || state.state === 'expired' || state.state === 'superseded') {
      renderTerminal(state);
      return;
    }
    switch (state.exec_state) {
      case 'phase1_running':
        captchaBox.innerHTML = '';
        captchaRendered = false;
        clearActions();
        setStatus('<span class="recover-spinner"></span>正在尝试签到并检测验证码状态…');
        schedulePoll(2500);
        break;
      case 'phase2_running':
        captchaBox.innerHTML = '';
        captchaRendered = false;
        clearActions();
        setStatus('<span class="recover-spinner"></span>正在提交验证结果并完成签到…');
        schedulePoll(2500);
        break;
      case 'awaiting_user':
        stopPolling();
        renderChallenge(state);
        break;
      default:
        stopPolling();
        captchaBox.innerHTML = '';
        captchaRendered = false;
        clearActions();
        if (state.detail) {
          setStatus(esc(state.detail));
        } else {
          setStatus('准备就绪。点击下方按钮开始恢复米游社社区签到。');
        }
        addButton('开始签到恢复', true, function () {
          startRecovery();
        });
    }
  }

  function renderUnauthenticated() {
    stopPolling();
    captchaBox.innerHTML = '';
    captchaRendered = false;
    clearActions();
    if (bootstrapKey) {
      setStatus('本链接用于恢复一次米游社社区签到验证码。点击按钮确认登录并开始处理，无需输入密码。');
      addButton('登录并开始处理验证码', true, function () {
        doExchange();
      });
      return;
    }
    resendUI('链接已失效或已被使用。如果你是账号本人，可以重新发送恢复邮件；新邮件只会发送到账号注册邮箱。');
  }

  function doExchange() {
    if (exchangeInFlight) {
      return;
    }
    exchangeInFlight = true;
    setStatus('正在验证链接…');
    postJSON('exchange', { key: bootstrapKey }).then(function (res) {
      exchangeInFlight = false;
      if (res.status !== 200 || !res.data.authenticated) {
        bootstrapKey = '';
        resendUI('链接已失效或已被使用。如果你是账号本人，可以重新发送恢复邮件；新邮件只会发送到账号注册邮箱。');
        return;
      }
      if (res.data.csrf_token) {
        saveCSRF(res.data.csrf_token);
      }
      if (window.history && window.history.replaceState) {
        window.history.replaceState(null, '', window.location.pathname);
      }
      bootstrapKey = '';
      renderState(res.data);
    }).catch(function () {
      exchangeInFlight = false;
      setStatus('网络错误，请稍后重试。');
    });
  }

  function startRecovery() {
    clearActions();
    captchaBox.innerHTML = '';
    captchaRendered = false;
    setStatus('<span class="recover-spinner"></span>正在启动…');
    postJSON('start', {}).then(function (res) {
      if (res.status === 403) {
        refresh(true);
        return;
      }
      if (res.status !== 200) {
        setStatus(esc((res.data && res.data.detail) || '操作失败，请稍后再试。'));
        refresh(false);
        return;
      }
      renderState(res.data);
      if (res.data.exec_state === 'phase1_running') {
        schedulePoll(2000);
      }
    }).catch(function () {
      setStatus('网络错误，请稍后再试。');
    });
  }

  function submitResolution(resolution) {
    clearActions();
    setStatus('<span class="recover-spinner"></span>正在提交验证结果…');
    postJSON('submit', resolution).then(function (res) {
      if (res.status !== 200) {
        setStatus(esc((res.data && res.data.detail) || '提交失败，请刷新验证码重试。'));
        refresh(false);
        return;
      }
      renderState(res.data);
      if (res.data.exec_state === 'phase2_running') {
        schedulePoll(2000);
      }
    }).catch(function () {
      setStatus('网络错误，请稍后再试。');
    });
  }

  function refresh(needCSRF) {
    fetchState(needCSRF).then(function (state) {
      if (state.csrf_token) {
        saveCSRF(state.csrf_token);
      }
      renderState(state);
    }).catch(function () {
      setStatus('网络错误，请检查连接后刷新页面。');
    });
  }

  if (!recoveryId) {
    setStatus('链接无效。');
    return;
  }
  refresh(!csrfToken);
})();
