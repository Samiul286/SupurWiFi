/* Portal controller: current API contracts, explicit view states, no legacy CGI workflow. */
(function () {
  'use strict';
  var api = window.SuperWiFiAPI;
  var messages = window.SuperWiFiMessages;
  var html = document.documentElement;
  function byID(id) { return document.getElementById(id); }
  function classNames(element){
    function has(name){return (' '+element.className+' ').indexOf(' '+name+' ')!==-1;}
    return {contains:has,add:function(name){if(!has(name))element.className+=(element.className?' ':'')+name;},remove:function(name){var words=element.className.split(/\s+/),kept=[];for(var i=0;i<words.length;i++)if(words[i]&&words[i]!==name)kept.push(words[i]);element.className=kept.join(' ');}};
  }
  function each(nodes, action) { for (var i = 0; i < nodes.length; i++) action(nodes[i]); }
  function text(id, value) { var el = byID(id); if (el) el.textContent = value; }
  function visible(id, yes) {
    var element = byID(id);
    if (yes) classNames(element).remove('is-hidden');
    else classNames(element).add('is-hidden');
    element.removeAttribute('hidden');
  }
  function storage(key, value) {
    try {
      if (value === undefined) return localStorage.getItem(key);
      localStorage.setItem(key, value);
    } catch (error) {}
    return null;
  }
  var queryParams = {};
  try {
    if (window.location && window.location.search) {
      var searchStr = window.location.search.substring(1);
      var pairs = searchStr.split('&');
      for (var pi = 0; pi < pairs.length; pi++) {
        var pair = pairs[pi].split('=');
        if (pair[0]) {
          queryParams[decodeURIComponent(pair[0])] = decodeURIComponent(pair[1] || '');
        }
      }
    }
  } catch (qe) {}
  var language = queryParams.lang || storage('swLang') || 'en';
  if (!messages[language]) language = 'en';
  var theme = queryParams.theme || storage('swTheme');
  if (theme !== 'light' && theme !== 'dark') {
    theme = window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light';
  }
  var palette = queryParams.palette || storage('swPalette');
  if (palette !== 'modern-indigo' && palette !== 'graphite-amber' && palette !== 'emerald') {
    palette = 'modern-indigo';
  }
  // tier.js owns capability detection; missing script falls back conservatively.
  if(!html.getAttribute('data-tier'))html.setAttribute('data-tier','legacy');
  var state = {
    challengeOwner: null, bindingRequired: false, kind: 'voucher', busy: false, session: null, connected: false, accountOnly: false,
    attempt: null, request: null, retry: null, poll: null, version: 0, label: '', preview: false, countdown: null, seconds: 5, connectFailed:false, countdownCancelled: false, switchConfirmation: false
  };
  function t(key) { return messages[language][key] || messages.en[key] || messages[language].err_server; }
  function bytes(value) {
    var number = Number(value || 0);
    if (!isFinite(number) || number < 0) return '—';
    var units = language === 'bn' ? ['বাইট','কেবি','এমবি','জিবি','টিবি'] : ['B','KiB','MiB','GiB','TiB'];
    var index = 0;
    while (number >= 1024 && index < units.length - 1) { number /= 1024; index++; }
    return number.toFixed(index ? 2 : 0).replace(/\.00$/, '') + ' ' + units[index];
  }
  // Separate numeric value and unit to avoid wrapping large balances on narrow screens.
  function writeAmount(element,value) {
    element.textContent='';
    var split=value.lastIndexOf(' ');
    if(split<0){element.textContent=value;return;}
    var number=document.createElement('span');number.className='amount-number';number.textContent=value.slice(0,split);element.appendChild(number);
    element.appendChild(document.createTextNode(' '));
    var unit=document.createElement('span');unit.className='amount-unit';unit.textContent=value.slice(split+1);element.appendChild(unit);
  }
  function speed(value) {
    var rate = Number(value || 0);
    return rate >= 1000000 ? (rate / 1000000).toFixed(1).replace(/\.0$/, '') + ' Mbps' : (rate / 1000).toFixed(0) + ' Kbps';
  }
  function date(value) {
    var time = new Date(value);
    if (isNaN(time.getTime())) return '—';
    try { return time.toLocaleString(language === 'bn' ? 'bn-BD' : 'en-GB', {year:'numeric',month:'short',day:'numeric',hour:'numeric',minute:'2-digit'}); }
    catch (error) { return time.toLocaleString(); }
  }
  // Keep the expiry day and time on deliberate lines on small screens.
  function writeExpiry(element,value) {
    var time=new Date(value);
    element.textContent='';
    if(isNaN(time.getTime())){element.textContent='—';return;}
    var day=document.createElement('span'),clock=document.createElement('span');
    day.className='expiry-day';clock.className='expiry-clock';
    try {
      var locale = language === 'bn' ? 'bn-BD' : 'en-GB';
      day.textContent=time.toLocaleDateString(locale,{year:'numeric',month:'short',day:'numeric'});
      clock.textContent=time.toLocaleTimeString(locale,{hour:'numeric',minute:'2-digit'});
    } catch(error){day.textContent=date(value);}
    element.appendChild(day);element.appendChild(clock);
  }
  function remainingTime(session) {
    // Show remaining duration at the last confirmed backend timestamp.
    var difference = Date.parse(session.expires_at) - Date.parse(session.server_time);
    if (!isFinite(difference)) return '—';
    var minutes = Math.max(0,Math.ceil(difference / 60000));
    var days = Math.floor(minutes / 1440); minutes %= 1440;
    var hours = Math.floor(minutes / 60); minutes %= 60;
    var result = [];
    if (days) result.push(days + (language === 'bn' ? ' দিন' : ' d'));
    if (hours) result.push(hours + (language === 'bn' ? ' ঘণ্টা' : ' h'));
    if (!days || !hours) result.push(minutes + (language === 'bn' ? ' মিনিট' : ' min'));
    return result.slice(0,2).join(' · ');
  }
  function connectionFeedback(key,error) {
    var element=byID('connection-feedback');
    visible('connection-feedback',!!key);
    element.className='connection-feedback'+(error?' error':'')+(key==='connection_success'?' success':'')+(key?'':' is-hidden');
    element.setAttribute('role',error?'alert':'status');
    element.textContent=key?(error?t('connection_failed')+' '+t(key):t(key)):'';
  }
  // Weekly schedule (allow-list windows, entity local time) as the user reads it.
  var DAY_ORDER = ['sat','sun','mon','tue','wed','thu','fri'];
  function dayNames(days) {
    var set = {}; each(days || [], function (d) { set[d] = true; });
    if (DAY_ORDER.every(function (d) { return set[d]; })) return t('days_all');
    var out = [], i = 0;
    while (i < 7) {
      if (!set[DAY_ORDER[i]]) { i++; continue; }
      var j = i; while (j + 1 < 7 && set[DAY_ORDER[j + 1]]) j++;
      out.push(j - i >= 2 ? t('day_' + DAY_ORDER[i]) + ' – ' + t('day_' + DAY_ORDER[j]) : (j > i ? t('day_' + DAY_ORDER[i]) + ', ' + t('day_' + DAY_ORDER[j]) : t('day_' + DAY_ORDER[i])));
      i = j + 1;
    }
    return out.join(', ');
  }
  function clockText(hm) { return hm === '24:00' || hm === '00:00' ? t('midnight') : hm; }
  function scheduleText(rules) {
    if (!rules || !rules.length) return '';
    return rules.map(function (r) { return dayNames(r.days) + ' ' + (r.from === '00:00' && r.to === '24:00' ? t('all_day') : clockText(r.from) + '–' + clockText(r.to)); }).join(' · ');
  }
  function scheduleDetail(d) {
    if (!d || !d.schedule) return '';
    var parts = [];
    if (d.schedule_opens_at) parts.push(t('schedule_opens') + ' ' + date(d.schedule_opens_at));
    parts.push(t('schedule_label') + ': ' + scheduleText(d.schedule));
    return parts.join(' — ');
  }
  function notice(key, error, detail) {
    var element = byID(error ? 'error-box' : 'info-box');
    classNames(byID('error-box')).remove('show');
    classNames(byID('info-box')).remove('show');
    visible('default-note', !key);
    if(state.preview && key){if(error){state.connectFailed=true;text('connect-label',t('connect_retry'));}visible('session-notice',false);connectionFeedback(key,error);return;}
    if(state.accountOnly && state.session && state.session.kind==='customer'){visible('session-notice',true);text('session-notice',t(key||accountOnlyKey('notice')));return;}
    visible('session-notice',!!key && !!state.session);
    text('session-notice',key?t(key):'');
    if (!key) return;
    text(error ? 'error-msg' : 'info-msg', t(key) + (detail ? ' ' + detail : ''));
    classNames(element).add('show');
  }
  function busy(yes) {
    state.busy = yes;
    byID('submit-btn').disabled = yes;
    byID('mode-voucher').disabled = yes;
    byID('mode-customer').disabled = yes;
    byID('submit-btn').setAttribute('aria-busy', yes ? 'true' : 'false');
    text('submit-label', yes ? t('msg_auth') : t('submit_text'));
    visible('cancel-login', yes);
  }
  function setKind(kind) {
    if (state.busy) return;
    state.kind = kind;
    var customer = kind === 'customer';
    visible('voucher-fields', !customer);
    visible('customer-fields', customer);visible('password-fields',customer);
    byID('password').disabled=!customer;byID('password').required=customer;byID('password').value='';byID('password').type='password';
    byID('password-toggle').setAttribute('aria-pressed','false');byID('password-toggle').setAttribute('aria-label',t('show_password'));
    byID('voucher').disabled = customer;
    byID('username').disabled = !customer;
    state.challengeOwner=null;
    state.bindingRequired = false;
    challengeFields();
    byID('binding-code').value = '';
    classNames(byID('mode-voucher'))[customer ? 'remove' : 'add']('active');
    classNames(byID('mode-customer'))[customer ? 'add' : 'remove']('active');
    byID('mode-voucher').setAttribute('aria-pressed', customer ? 'false' : 'true');
    byID('mode-customer').setAttribute('aria-pressed', customer ? 'true' : 'false');
    var note=byID('note-text');note.setAttribute('data-i18n',customer?'welcome_customer':'welcome_voucher');note.textContent=t(note.getAttribute('data-i18n'));
    cancelAttempt();
    notice(null);
    syncGuestNav();
  }
  /* Bottom bar before sign-in: card login, user login, Taafi, more. */
  function syncGuestNav(){
    var home=byID('tab-home'),taafi=byID('tab-taafi'),about=byID('tab-about');
    var current=classNames(taafi).contains('active')?'taafi':classNames(about).contains('active')?'more':(state.kind==='customer'?'customer':'voucher');
    if(!classNames(home).contains('active')&&current!=='taafi'&&current!=='more')current='';
    each(document.querySelectorAll('.guest-btn'),function(button){var on=button.getAttribute('data-guest')===current;classNames(button)[on?'add':'remove']('active');button.setAttribute('aria-pressed',on?'true':'false');});
  }
  function challengeFields() {
    visible('binding-fields', state.bindingRequired);
    byID('binding-code').disabled = !state.bindingRequired;
    // A binding can become known in another tab/node while this form stays open.
    // Empty codes must reach preview so the backend can reevaluate that identity.
    byID('binding-code').required = false;
  }
  function credentialOwner(payload) {
    return payload.kind+':'+(payload.kind==='customer'?payload.username:payload.voucher_code);
  }
  function resetBindingChallenge() {
    state.bindingRequired=false; state.challengeOwner=null;
    byID('binding-code').value=''; challengeFields();
  }
  function credentialsChanged() {
    cancelAttempt(); state.preview=false; state.accountOnly=false; state.session=null;
    if (this.id === 'voucher' || this.id === 'username' || this.id==='password') {
      state.bindingRequired=false;
      byID('binding-code').value='';
    }
    challengeFields(); notice(null); render();
  }
  function quotas() {
    var list = byID('packages-list');
    while (list.firstChild) list.removeChild(list.firstChild);
    var session = state.session;
    if ((!state.connected && !state.preview && !state.accountOnly) || !session) { appendLoginRequired(list, t('login_required')); return; }
    var grants = session.quota_grants || [];
    if (session.kind === 'voucher' || (!grants.length && !state.accountOnly)) {
      if (session.eligible_remaining_bytes || session.consumed_bytes) {
        grants = [{limit_bytes: String(Number(session.eligible_remaining_bytes) + Number(session.consumed_bytes)),
          consumed_bytes: session.consumed_bytes, remaining_bytes: session.eligible_remaining_bytes,
          expires_at: session.time_window_end || session.expires_at, starts_at:session.time_window_start}];
      }
    }
    if (!grants.length) { appendMessage(list, t('no_quotas')); return; }
    each(grants, function (grant, index) {
      var card = document.createElement('article'); card.className = 'quota-card';
      var header = document.createElement('div'); header.className = 'list-heading';
      
      var titleWrap = document.createElement('div'); titleWrap.className = 'pkg-title-wrap';
      var cube = document.createElement('span'); cube.className = 'pkg-cube-badge';
      cube.innerHTML = '<svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" aria-hidden="true"><path d="M4 5h16v5a2 2 0 0 0 0 4v5H4v-5a2 2 0 0 0 0-4V5Z"/><path d="M14 5v3m0 3v2m0 3v3" stroke-linecap="round"/></svg>';
      titleWrap.appendChild(cube);
      
      var title = document.createElement('h2');
      title.textContent = t('internet_plan');
      titleWrap.appendChild(title);
      header.appendChild(titleWrap);

      var future = grant.starts_at && Date.parse(grant.starts_at) > Date.parse(session.server_time);
      var expired = grant.expires_at && Date.parse(grant.expires_at) <= Date.parse(session.server_time);
      var isUnlimited = Number(grant.limit_bytes) <= 0;
      var isEmpty = !isUnlimited && Number(grant.remaining_bytes) <= 0;
      if (future || expired || isEmpty) card.className += ' quota-muted';

      var pill = document.createElement('span');
      if (future) {
        pill.className = 'status-pill status-future';
        pill.textContent = t('status_future_pill');
      } else if (expired || isEmpty) {
        pill.className = 'status-pill status-ended';
        pill.textContent = t(expired ? 'status_ended_pill' : 'status_used_pill');
      } else {
        pill.className = 'status-pill status-active';
        pill.textContent = t('status_active_pill');
      }
      header.appendChild(pill);
      card.appendChild(header);

      var balances=document.createElement('div');balances.className='package-balances';
      var dataBox=document.createElement('div');dataBox.className='package-balance package-data';
      var quotaLimit=Number(grant.limit_bytes),quotaRemaining=Number(grant.remaining_bytes);
      var dataPct=isUnlimited?100:(isFinite(quotaLimit)&&quotaLimit>0&&isFinite(quotaRemaining)?Math.min(100,Math.max(0,Math.round(quotaRemaining/quotaLimit*100))):null);
      dataBox.appendChild(packageGauge(dataPct,'package-data-percent'));
      var dataLabel=document.createElement('span');dataLabel.className='package-balance-label';dataLabel.textContent=t('data_left');dataBox.appendChild(dataLabel);
      var dataValue=document.createElement('strong');dataValue.className='package-balance-value';writeAmount(dataValue,isUnlimited?t('unlimited'):bytes(grant.remaining_bytes));dataBox.appendChild(dataValue);balances.appendChild(dataBox);
      var timeBox=document.createElement('div');timeBox.className='package-balance package-time';
      var begin=Date.parse(grant.starts_at),end=Date.parse(grant.expires_at),now=Date.parse(session.server_time);
      var timePct=isFinite(begin)&&isFinite(end)&&isFinite(now)&&end>begin?Math.min(100,Math.max(0,Math.ceil((end-now)/(end-begin)*100))):null;
      timeBox.appendChild(packageGauge(timePct,'package-time-percent'));
      var timeMeta=document.createElement('div');timeMeta.className='package-time-meta';
      var timeLabel=document.createElement('span');timeLabel.className='package-balance-label';timeLabel.textContent=t('time_left');timeMeta.appendChild(timeLabel);
      var timeValue=document.createElement('strong');timeValue.className='package-balance-value';timeValue.textContent=grant.expires_at?remainingTime({expires_at:grant.expires_at,server_time:session.server_time}).replace(' · ',' / '):t('unlimited');timeMeta.appendChild(timeValue);timeBox.appendChild(timeMeta);balances.appendChild(timeBox);card.appendChild(balances);
      var datesRow = document.createElement('div'); datesRow.className = 'package-dates-row is-hidden';
      if (grant.starts_at) {
        var startCell = document.createElement('div'); startCell.className = 'pkg-date-cell';
        startCell.innerHTML = '<span class="date-icon"><svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect x="3" y="4" width="18" height="18" rx="2" ry="2"/><line x1="16" y1="2" x2="16" y2="6"/><line x1="8" y1="2" x2="8" y2="6"/><line x1="3" y1="10" x2="21" y2="10"/></svg></span><div class="date-text"><span class="date-lbl">' + t('starts') + '</span><strong class="date-val">' + date(grant.starts_at) + '</strong></div>';
        datesRow.appendChild(startCell);
      }
      var expCell = document.createElement('div'); expCell.className = 'pkg-date-cell';
      expCell.innerHTML = '<span class="date-icon"><svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><circle cx="12" cy="12" r="10"/><polyline points="12 6 12 12 16 14"/></svg></span><div class="date-text"><span class="date-lbl">' + t('expires') + '</span><strong class="date-val">' + (grant.expires_at ? date(grant.expires_at) : t('unlimited')) + '</strong></div>';
      datesRow.appendChild(expCell);
      
      appendDetail(datesRow,t('total_label'),isUnlimited?t('unlimited'):bytes(grant.limit_bytes));
      var limits=document.createElement('div');limits.className='package-service-limits';
      var limitsTitle=document.createElement('h3');limitsTitle.textContent=t('current_service_limits');limits.appendChild(limitsTitle);
      if(session.download_bps!==undefined)appendDetail(limits,t('speed_down'),speed(session.download_bps));
      if(session.upload_bps!==undefined)appendDetail(limits,t('speed_up'),speed(session.upload_bps));
      if(limits.childNodes.length>1)datesRow.appendChild(limits);

      card.appendChild(datesRow);

      var detailsBtn = document.createElement('button');
      detailsBtn.type = 'button';
      detailsBtn.className = 'btn-pkg-details';
      detailsBtn.innerHTML = '<span>' + (t('view_details') || 'Plan details') + '</span><svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="m15 18-6-6 6-6"/></svg>';
      detailsBtn.setAttribute('aria-expanded','false');detailsBtn.addEventListener('click',function(){var expanded=detailsBtn.getAttribute('aria-expanded')==='true';datesRow.className='package-dates-row'+(expanded?' is-hidden':'');detailsBtn.setAttribute('aria-expanded',String(!expanded));});
      card.appendChild(detailsBtn);

      list.appendChild(card);
    });
    if (session.quota_grant_count > grants.length) appendMessage(list, t('more_quotas'));
  }
  function remainingLevel(percent) {return percent===null?'unknown':(percent<=15?'low':(percent<=35?'medium':'high'));}
  function packageGauge(percent,valueClass) {
    var ring=document.createElement('span');ring.className='package-gauge';ring.setAttribute('data-remaining-level',remainingLevel(percent));
    ring.innerHTML='<svg viewBox="0 0 40 40" aria-hidden="true"><circle class="package-gauge-track" cx="20" cy="20" r="16"/><circle class="package-gauge-fill" transform="rotate(-90 20 20)" cx="20" cy="20" r="16" stroke-dasharray="100.53 100.53" stroke-dashoffset="'+(percent===null?100.53:(100-percent)*1.0053)+'"/></svg>';
    var value=document.createElement('span');value.className='package-gauge-value '+valueClass;value.textContent=percent===null?'—':percent+'%';ring.appendChild(value);return ring;
  }
  function appendMessage(parent, value) {
    var element = document.createElement('p'); element.className = 'empty-state'; element.textContent = value; parent.appendChild(element);
  }
  function appendLoginRequired(parent, value) {
    var wrap = document.createElement('div'); wrap.className = 'empty-state-wrap';
    var element = document.createElement('p'); element.className = 'empty-state'; element.textContent = value; wrap.appendChild(element);
    var btn = document.createElement('button'); btn.type = 'button'; btn.className = 'btn-empty-action'; btn.textContent = t('sign_in');
    btn.addEventListener('click', function () { showTab('tab-home'); });
    wrap.appendChild(btn); parent.appendChild(wrap);
  }
  function appendMetric(parent,label,value,extra) {
    var cell=document.createElement('div');cell.className='list-metric'+(extra?' '+extra:'');
    var caption=document.createElement('span');caption.textContent=label;cell.appendChild(caption);
    var amount=document.createElement('strong');writeAmount(amount,value);cell.appendChild(amount);parent.appendChild(cell);
  }
  function appendDetail(parent,label,value) {
    var row=document.createElement('p');row.className='list-detail';
    var caption=document.createElement('span');caption.textContent=label;row.appendChild(caption);
    var content=document.createElement('span');content.textContent=value;row.appendChild(content);parent.appendChild(row);
  }
  function render() {
    var session = state.session;
    var readOnlyCustomer = state.accountOnly && !!session && session.kind === 'customer';
    var inView = state.connected || state.preview || readOnlyCustomer;
    visible('login-form', !inView);
    visible('login-reminder', !inView);
    visible('help-back-login', !inView);
    classNames(byID('session-info'))[inView ? 'add' : 'remove']('show');
    classNames(byID('session-info'))[state.connected ? 'remove' : 'add']('disconnected');
    classNames(byID('session-info'))[readOnlyCustomer ? 'add' : 'remove']('read-only');
    visible('btn-logout', state.connected || readOnlyCustomer);
    visible('connect-controls', state.preview);
    visible('connect-now',state.preview && !state.busy);
    connectionFeedback(state.connected?'connection_success':(state.preview&&state.busy?'connection_connecting':(state.preview&&state.switchConfirmation?'switch_confirmation_required':null)),false);
    byID('connect-now').disabled=state.busy || !state.attempt;
    text('connect-label',t(state.busy?'connection_connecting':(state.connectFailed?'connect_retry':(state.switchConfirmation?'switch_accept':'connect_now'))));
    visible('countdown-row',state.preview && !state.countdownCancelled && !state.busy);
    text('countdown-value', String(state.seconds));
    visible('btn-use-other-voucher', state.preview);
    if (session) {
      text('hero-caption-text', t(session.kind === 'voucher' ? 'active_card_label' : 'active_identity_label'));
      text('si-voucher-code', session.display_name || state.label || t(session.kind === 'customer' ? 'mode_customer' : 'mode_voucher'));
      writeAmount(byID('si-down'), speed(session.download_bps));
      writeAmount(byID('si-up'), speed(session.upload_bps));
      var topRate=Math.max(1,Number(session.download_bps)||0,Number(session.upload_bps)||0);
      byID('speed-down-arc').setAttribute('stroke-dasharray',(Math.max(0,Number(session.download_bps)||0)/topRate*100)+' 100');
      byID('speed-up-arc').setAttribute('stroke-dasharray',(Math.max(0,Number(session.upload_bps)||0)/topRate*100)+' 100');
      writeAmount(byID('si-rem'), session.unlimited ? t('unlimited') : bytes(session.eligible_remaining_bytes));
      writeExpiry(byID('si-expiry'),session.expires_at);
      var timeElement=byID('si-time-left');timeElement.textContent='';if(!session.expires_at){timeElement.textContent=t('unlimited');}else{each(remainingTime(session).split(' · '),function(part){var line=document.createElement('span');line.className='time-part';var pair=part.split(' ');var digit=document.createElement('span');digit.className='amount-number';digit.textContent=pair.shift();line.appendChild(digit);var unit=document.createElement('span');unit.className='time-unit';unit.textContent=' '+pair.join(' ');line.appendChild(unit);timeElement.appendChild(line);});}
      writeAmount(byID('si-today'), bytes(session.today_consumed_bytes));
      writeAmount(byID('si-yesterday'), bytes(session.previous_day_consumed_bytes));
      var topDaily=Math.max(1,Number(session.today_consumed_bytes)||0,Number(session.previous_day_consumed_bytes)||0);
      byID('daily-today-fill').setAttribute('stroke-dasharray',(Math.max(0,Number(session.today_consumed_bytes)||0)/topDaily*100)+' 100');
      byID('daily-yesterday-fill').setAttribute('stroke-dasharray',(Math.max(0,Number(session.previous_day_consumed_bytes)||0)/topDaily*100)+' 100');
      var scheduleLine = scheduleText(session.schedule); text('si-schedule', scheduleLine || '—'); visible('schedule-row', !!scheduleLine);

      var isUnlim = !!session.unlimited;
      var usedNum = Number(session.consumed_bytes) || 0;
      var remNum = Number(session.eligible_remaining_bytes) || 0;
      var totNum = usedNum + remNum;
      var pctRem = isUnlim ? 100 : (totNum > 0 ? Math.round((remNum / totNum) * 100) : 0);
      if (pctRem < 0) pctRem = 0;
      if (pctRem > 100) pctRem = 100;
      var heroTotEl = byID('hero-total-lbl');
      if (heroTotEl) writeAmount(heroTotEl, isUnlim ? t('unlimited') : (totNum > 0 ? bytes(totNum) : '—'));

      byID('quota-gauge-fill').parentNode.parentNode.setAttribute('data-remaining-level',remainingLevel(pctRem));
      var heroUsedEl=byID('hero-used-lbl');if(heroUsedEl)writeAmount(heroUsedEl,bytes(usedNum));
      var pctUsed=isUnlim?0:(totNum>0?100-pctRem:0);text('used-gauge-value',isUnlim?'∞':(pctUsed+'%'));var usedGauge=byID('used-gauge-fill');if(usedGauge)usedGauge.setAttribute('stroke-dasharray',(pctUsed*1.0053)+' 100.53');
      var quotaGauge=byID('quota-gauge-fill');if(quotaGauge)quotaGauge.setAttribute('stroke-dasharray',(pctRem*1.0053)+' 100.53');
      var timeStart=Date.parse(session.time_window_start),timeEnd=Date.parse(session.time_window_end),timeNow=Date.parse(session.server_time);
      var timePercent=isFinite(timeStart)&&isFinite(timeEnd)&&isFinite(timeNow)&&timeEnd>timeStart?Math.max(0,Math.min(100,Math.round((timeEnd-timeNow)/(timeEnd-timeStart)*100))):null;
      text('time-gauge-value',timePercent===null?'—':timePercent+'%');
      byID('time-gauge-value').parentNode.setAttribute('data-remaining-level',remainingLevel(timePercent));
      var timeGauge=byID('time-gauge-fill');if(timeGauge)timeGauge.setAttribute('stroke-dasharray',timePercent===null?'0 100.53':(timePercent*1.0053)+' 100.53');
      var balanceWarnings=[];
      if(readOnlyCustomer){balanceWarnings.push(t(accountOnlyKey('badge')));}
      else{if(!isUnlim&&totNum>0&&pctRem<=15)balanceWarnings.push(t('balance_low'));if(timePercent!==null&&timePercent<=15)balanceWarnings.push(t('validity_low'));var closesAt=Date.parse(session.schedule_closes_at);if(isFinite(closesAt)&&isFinite(timeNow)&&closesAt-timeNow<=30*60000)balanceWarnings.push(t('schedule_closing')+' '+date(session.schedule_closes_at));}
      text('balance-alert',balanceWarnings.join(' · '));visible('balance-alert',balanceWarnings.length>0);
    }
    if (session) {
      var ra = byID('reminder-audio');
      if (ra && !ra.paused) ra.pause();
      document.body.className = (document.body.className.replace(/\b(has-session|card-session|account-readonly)\b/g, '') + ' has-session' + (session.kind === 'voucher' ? ' card-session' : '') + (readOnlyCustomer ? ' account-readonly' : '')).replace(/\s+/g, ' ').trim();
      if (session.kind === 'voucher' && !classNames(byID('tab-home')).contains('active')) showTab('tab-home');
    } else {
      document.body.className = document.body.className.replace(/\b(has-session|card-session|account-readonly)\b/g, '').replace(/\s+/g, ' ').trim();
    }
    text('app-status-label',t(state.connected?'status_online':'status_offline'));
    byID('app-status').setAttribute('title',t(state.connected?'status_online':'status_offline'));
    byID('app-status').className='app-status connection-indicator'+(state.connected?' online':'');
    quotas();
  }
  function networkTitle(value) {
    text('network-title',value);byID('network-title').setAttribute('title',value);
    byID('network-title').setAttribute('lang',/[\u0980-\u09ff]/.test(value)?'bn':'en');
  }
  function applyLanguage() {
    html.setAttribute('lang', language); html.setAttribute('dir', 'ltr');
    each(document.querySelectorAll('[data-i18n]'), function (element) { element.textContent = t(element.getAttribute('data-i18n')); });
    if(presentation&&presentation.title)networkTitle(presentation.title);else networkTitle(byID('network-title').textContent);
    each(document.querySelectorAll('[data-i18n-ph]'), function (element) { element.setAttribute('placeholder', t(element.getAttribute('data-i18n-ph'))); });
    byID('tab-home').setAttribute('aria-label',t('tab_home'));
    if(typeof buildTicker==='function')buildTicker();
    byID('session-info').setAttribute('aria-label',t('account_overview'));
    byID('settings-toggle').setAttribute('aria-label',t('settings_title'));
    byID('close-settings').setAttribute('aria-label',t('close_settings'));
    document.querySelector('.login-modes').setAttribute('aria-label',t('choose_login'));
    document.querySelector('.bottom-nav').setAttribute('aria-label',t('main_navigation'));
    byID('copy-mac').setAttribute('aria-label',t('copy_device_mac'));byID('more-copy-mac').setAttribute('aria-label',t('copy_device_mac'));
    byID('cancel-countdown').setAttribute('aria-label',t('cancel_auto'));
    byID('cancel-countdown').setAttribute('title',t('cancel_auto'));
    text('lang-sub-text', language === 'bn' ? 'বাংলা' : 'English');
    text('lang-btn-text', language === 'bn' ? 'English' : 'বাংলা');
    text('theme-sub-text', t(theme === 'dark' ? 'mode_dark' : 'mode_light'));
    text('theme-btn-text', t('btn_switch'));
    text('palette-sub-text', t(palette === 'emerald' ? 'palette_emerald' : (palette === 'graphite-amber' ? 'palette_amber' : 'palette_indigo')));
    text('palette-btn-text', t('btn_switch'));
    byID('password-toggle').setAttribute('aria-label',t(byID('password').type==='password'?'show_password':'hide_password'));
    storage('swLang', language); busy(state.busy); if (state.accountOnly) notice(accountOnlyKey('notice'), false); render();
    if (devicesState && devicesState.result) renderDevices();
  }
  function applyPalette() {
    html.setAttribute('data-palette', palette);
    text('palette-sub-text', t(palette === 'emerald' ? 'palette_emerald' : (palette === 'graphite-amber' ? 'palette_amber' : 'palette_indigo')));
    text('palette-btn-text', t('btn_switch'));
    storage('swPalette', palette);
  }
  function applyTheme() {
    html.setAttribute('data-theme', theme);
    text('theme-sub-text', t(theme === 'dark' ? 'mode_dark' : 'mode_light'));
    storage('swTheme', theme);
  }
  function cancelAttempt() {
    state.connectFailed=false; state.switchConfirmation=false;
    state.version++;
    window.clearTimeout(state.countdown); state.countdown=null;
    window.clearTimeout(state.retry); state.retry = null;
    if (state.request) state.request.cancel();
    state.request = null; state.attempt = null;
    busy(false);
  }
  function admitted(decision) {
    state.session = decision; state.connected = true; state.preview=false; state.accountOnly=false; window.clearTimeout(state.countdown); state.countdown=null;
    state.attempt = null; state.request = null; state.switchConfirmation=false;
    byID('password').value='';resetBindingChallenge();
    busy(false); notice(null); render(); schedulePoll();
    if(classNames(byID('tab-connections')).contains('active'))openConnections();
    // Local previews stay open; the daily consumption remains visible on real portals too.
    // Native captive windows detect authorized traffic through their own connectivity checks.
  }
  function accountOnlyKey(part) {
    var paused = state.session && state.session.reason === 'paused';
    if (part === 'badge') return paused ? 'paused_badge' : 'quota_ended_badge';
    if (part === 'devices') return paused ? 'paused_devices_note' : 'quota_ended_devices_note';
    return paused ? 'paused_account_notice' : 'quota_ended_account_notice';
  }
  function enterAccountOnly(decision) {
    if (!decision || decision.kind !== 'customer') return;
    window.clearTimeout(state.countdown); state.countdown=null; state.countdownCancelled=true;
    state.session = decision; state.connected = false; state.preview=false; state.accountOnly=true;
    state.attempt = null; state.request = null; state.switchConfirmation=false;
    byID('password').value='';resetBindingChallenge();
    busy(false); notice(accountOnlyKey('notice'), false); render(); schedulePoll();
    if(classNames(byID('tab-connections')).contains('active'))openConnections();
  }
  function sendAttempt() {
    var attempt = state.attempt;
    if (!attempt) return;
    var version = state.version;
    state.request = api.request(attempt.operation, attempt.payload, function (error, decision) {
      if (version !== state.version) return;
      state.request = null;
      if (error) { busy(false);render();notice(error.code, true); return; }
      if(decision.next_step==='password_required' && state.kind==='customer'){state.preview=false;state.connected=false;state.accountOnly=false;state.session=null;state.attempt=null;resetBindingChallenge();busy(false);render();notice('password_required',false);byID('password').focus();return;}
      if (decision.next_step === 'binding_code_required') {
        state.preview=false; state.connected=false; state.accountOnly=false; state.session=null; state.attempt=null;
        window.clearTimeout(state.countdown);state.countdown=null;
        state.challengeOwner=credentialOwner(attempt.payload);state.bindingRequired=true;
        challengeFields(); busy(false); render(); notice('binding_code_required',false);
        byID('binding-code').focus(); return;
      }
      if (decision.next_step === 'account_only' && decision.kind === 'customer') {
        if (attempt.operation === 'preview') {
          state.attempt.operation = state.attempt.confirmOperation;
          state.attempt.payload.request_id = api.requestID();
          sendAttempt();
          return;
        }
        enterAccountOnly(decision);
        return;
      }
      if (decision.decision === 'ready') {
        resetBindingChallenge();
        state.session=decision; state.preview=true; state.connected=false;state.accountOnly=false;state.seconds=5;state.connectFailed=false;state.countdownCancelled=false;
        state.switchConfirmation=decision.next_step === 'switch_confirmation_required';
        if (decision.switch_id) state.attempt.payload.switch_id=decision.switch_id;
        state.attempt.operation=state.attempt.confirmOperation;
        busy(false);notice(state.switchConfirmation?'switch_confirmation_required':null,false);render(); tickCountdown();return;
      }
      if (decision.decision === 'continue') { admitted(decision); return; }
      if (decision.decision === 'wait' && (decision.reason === 'handover_pending' || decision.reason === 'switch_pending')) {
        notice(decision.reason, false);
        busy(true);
        state.retry = window.setTimeout(sendAttempt, Math.max(5, Math.min(30, decision.retry_after_seconds || 10)) * 1000);
        return;
      }
      state.attempt = null; state.preview=false; state.accountOnly=false; state.session=null;
      busy(false);render();notice(decision.reason, true, decision.reason === 'schedule_closed' ? scheduleDetail(decision) : '');
    });
  }
  function tickCountdown() {
    window.clearTimeout(state.countdown);
    if (!state.preview || state.countdownCancelled) return;
    state.countdown=window.setTimeout(function(){
      state.seconds--;text('countdown-value',String(state.seconds));
      if (state.seconds<=0) confirmConnection(); else tickCountdown();
    },1000);
  }
  function confirmConnection(){
    if(!state.preview || state.busy || !state.attempt)return;
    window.clearTimeout(state.countdown);state.countdownCancelled=true;
    if(!state.attempt.confirmed){state.attempt.payload.request_id=api.requestID();if(state.attempt.operation==='resume')state.attempt.payload.kind='remembered';if(state.switchConfirmation)state.attempt.payload.confirm_switch=true;state.attempt.confirmed=true;}
    busy(true); render();notice('connection_connecting',false);sendAttempt();
  }
  function normalizedCode(value) {
    return value.replace(/[\u200e\u200f\u202a-\u202e\u200b\ufeff]/g, '').replace(/[٠-٩۰-۹]/g, function (digit) {
      var code = digit.charCodeAt(0); return String(code >= 1776 ? code - 1776 : code - 1632);
    }).replace(/^\s+|\s+$/g, '');
  }
  function login(event) {
    event.preventDefault();
    if (state.busy) return;
    var payload = {kind: state.kind};
    if (state.kind === 'voucher') {
      payload.voucher_code = normalizedCode(byID('voucher').value);
      if (!/^[A-Za-z0-9_-]{2,32}$/.test(payload.voucher_code)) { notice('err_format', true); byID('voucher').focus(); return; }
    } else {
      payload.username = normalizedCode(byID('username').value);
      if (!payload.username) { notice('field_required', true);byID('username').focus();return; }
      payload.password=byID('password').value;
      if(!payload.password){notice('password_required',true);byID('password').focus();return;}
    }
    if (state.challengeOwner && state.challengeOwner!==credentialOwner(payload)) {
      resetBindingChallenge();
      challengeFields();
    }
    if (state.bindingRequired) {
      payload.binding_code=normalizedCode(byID('binding-code').value);
      if (payload.binding_code && !/^[0-9]{4}$/.test(payload.binding_code)) { notice('invalid_binding_code',true); byID('binding-code').focus(); return; }
    }
    // Reuse an ambiguous attempt ID only when every supplied credential is identical.
    var previous = state.attempt;
    var same = previous && (previous.operation === 'preview' || previous.operation === 'login') && previous.payload.kind === payload.kind &&
      previous.payload.binding_code === payload.binding_code && previous.payload.username === payload.username && previous.payload.password === payload.password && previous.payload.voucher_code === payload.voucher_code;
    var id = same ? previous.payload.request_id : api.requestID();
    cancelAttempt(); payload.request_id = id;
    state.attempt = {operation: 'preview', confirmOperation:'login', payload: payload};
    state.label = state.kind === 'customer' ? payload.username : payload.voucher_code;
    busy(true); notice('msg_auth', false); sendAttempt();
  }
  function resume() {
    if (state.busy) return;
    cancelAttempt();
    state.attempt = {operation: 'preview', confirmOperation:'resume', payload: {kind:'remembered',request_id: api.requestID()}};
    state.connected = false; state.preview=false;
    busy(true); render(); notice('msg_auth', false); sendAttempt();
  }
  function schedulePoll() {
    window.clearTimeout(state.poll);
    if (!state.connected && !state.accountOnly) return;
    state.poll = window.setTimeout(function () {
      if (document.hidden || state.busy) { schedulePoll(); return; }
      var version = state.version;
      api.request('status', null, function (error, result) {
        if (version !== state.version) return;
        if (error) { notice('refresh_failed', false); schedulePoll(); return; }
        if (!result.connected) {
          if (result.read_only && result.session && result.session.kind === 'customer') {
            if (!state.accountOnly) {
              enterAccountOnly(result.session);
            } else {
              state.session = result.session;
              notice(accountOnlyKey('notice'), false);
              render();
              if (classNames(byID('tab-connections')).contains('active')) openConnections();
              schedulePoll();
            }
            return;
          }
          showLogin(); notice(result.reason || 'disconnected', false, result.reason === 'schedule_closed' ? scheduleDetail(result.session) : ''); return;
        }
        state.session = result.session; render();
        if(classNames(byID('tab-connections')).contains('active') && classNames(byID('device-editor')).contains('is-hidden') && !(devicesState.mutation && devicesState.mutation.running))openConnections();
        notice(null, false);
        schedulePoll();
      });
    }, 20000);
  }
  function showLogin(skipFocus) {
    var previous = state.session;
    clearDevices();
    cancelAttempt(); window.clearTimeout(state.poll); state.poll = null;
    state.connected = false; state.preview = false; state.accountOnly = false; state.session = null; state.label = '';
    if (previous && previous.kind === 'customer') {
      setKind('customer');
      byID('username').value = previous.display_name || byID('username').value;
    } else {
      setKind(state.kind);
      byID('voucher').value = '';
    }
    byID('password').value='';byID('binding-code').value=''; notice(null); render(); showTab('tab-home');
    if (!skipFocus) byID(state.kind === 'customer' ? 'password' : 'voucher').focus();
  }
  function setLogoutBusy(yes) {
    var btn = byID('btn-logout');
    if (!btn) return;
    btn.disabled = yes;
    btn.setAttribute('aria-busy', yes ? 'true' : 'false');
    var lbl = btn.querySelector('[data-i18n="btn_logout"]') || btn;
    lbl.textContent = t(yes ? 'btn_logging_out' : 'btn_logout');
  }
  function logout() {
    clearDevices(); cancelAttempt(); var version = state.version; setLogoutBusy(true);
    api.request('logout', {}, function (error) {
      if (version !== state.version) return;
      setLogoutBusy(false);
      if (error) { notice(error.code, true); if (classNames(byID('tab-connections')).contains('active')) openConnections(); return; }
      showLogin(true);
    });
  }
  function activate(element, action) {
    element.addEventListener('click', action);
    element.addEventListener('keydown', function (event) {
      if (event.keyCode === 13 || event.keyCode === 32) { event.preventDefault(); action(); }
    });
  }
  function copy(value, messageID) {
    if (!value || value === '—' || value === '...') return;
    var input = document.createElement('textarea');
    input.value = value; input.className = 'copy-buffer'; input.readOnly = true;
    input.setAttribute('readonly', '');
    document.body.appendChild(input); input.select();
    try { input.setSelectionRange(0, 99999); } catch (error) {}
    var success = false;
    try { success = document.execCommand('copy'); } catch (error) {}
    document.body.removeChild(input);
    text(messageID,t(success ? 'copied' : 'copy_failed'));
  }
  var connectionItems=[];
  function showTab(target){
    var hasTaafiBtn=!!document.querySelector('.bottom-nav:not(.guest-nav) [data-target="tab-taafi"]');
    var navTarget=(target==='tab-taafi' && !hasTaafiBtn)?'tab-about':target;
    each(document.querySelectorAll('.tab-btn'),function(button){var active=button.getAttribute('data-target')===navTarget;classNames(button)[active?'add':'remove']('active');button.setAttribute('aria-pressed',active?'true':'false');});
    each(document.querySelectorAll('.tab-content'),function(page){classNames(page)[page.id===target?'add':'remove']('active');});
    byID('connections-modal').setAttribute('aria-hidden',target==='tab-connections'?'false':'true');
    window.scrollTo(0,0);
    syncGuestNav();
  }
  function closeConnections(){showTab('tab-home');}
  function disconnectScope(scope,node){
    if(state.accountOnly)return;
    if(scope!=='device' && !canManageDevices()){devicesError({code:'primary_device_required'});return;}
    each(byID('connections-modal').querySelectorAll('button'),function(b){b.disabled=true;});
    var version=devicesState.version;
    api.request('disconnect',{scope:scope,node_id:node||''},function(error){
      if(version!==devicesState.version)return;
      each(byID('connections-modal').querySelectorAll('button'),function(b){b.disabled=false;});
      text('connections-message',t(error?error.code:'disconnect_requested'));
      if(error){setDeviceBusy(false);renderDevices();return;}
      var current=scope==='all' || scope==='device';each(connectionItems,function(item){if(item.current&&item.node_id===node)current=true;});
      if(current){showLogin(true);}
      else openConnections('remote_disconnect_pending');
    });
  }
  var devicesState={version:0,requests:[],result:null,connections:null,loading:false,mutation:null,editID:null};
  function clearDevices() {
    devicesState.version++;
    each(devicesState.requests,function(handle){handle.cancel();}); devicesState.requests=[];
    devicesState.result=null; devicesState.connections=null; devicesState.mutation=null; devicesState.editID=null; devicesState.loading=false;
    connectionItems=[];
    byID('connections-list').textContent=''; text('devices-count','—'); byID('devices-slots').textContent='';
    closeDeviceEditor();
    visible('connection-actions',false);visible('devices-role-note',false);visible('add-device',false);visible('device-limit-note',false);
    text('devices-role-note','');text('connections-message','');
  }
  function canManageDevices() {
    var result=devicesState.result;
    return !!result && !state.accountOnly && result.read_only!==true && result.can_manage_devices===true && result.device_role==='primary';
  }
  function registeredDevice(id) {
    var found=null;each((devicesState.result&&devicesState.result.devices)||[],function(device){if(device.id===id)found=device;});return found;
  }
  function deviceTitle(device) {
    if(device.name)return device.name;
    return t(device.device_role==='primary'?'role_primary':'unnamed_device');
  }
  var dialogReturn=null;
  function dialog(id,open) {
    var modal=byID(id);
    if(open){dialogReturn=document.activeElement;}
    classNames(modal)[open?'add':'remove']('show');modal.setAttribute('aria-hidden',open?'false':'true');
    classNames(document.body)[open?'add':'remove']('dialog-open');
    if(!open && dialogReturn && dialogReturn.focus){try{dialogReturn.focus();}catch(e){}dialogReturn=null;}
  }
  function closeDeviceEditor() {
    dialog('device-modal',false);byID('device-name').value='';text('device-editor-error','');devicesState.editID=null;
  }
  function deviceEditor(device) {
    if(!canManageDevices()){devicesError({code:'primary_device_required'});return;}
    if(!device && devicesState.result.available_slots<=0){devicesError({code:'registered_device_limit'});return;}
    devicesState.editID=device?device.id:null;
    text('device-editor-title',t(device?'edit_device_title':'add_device_title'));
    byID('device-name').value=device?device.name:'';text('device-editor-error','');
    var type=(device&&deviceIcons[device.device_type])?device.device_type:'mobile';
    each(document.getElementsByName('device-type'),function(radio){radio.checked=radio.value===type;});
    dialog('device-modal',true);byID('device-name').focus();
  }
  var confirmAction=null;
  function askConfirm(title,body,okLabel,action) {
    text('confirm-title',title);text('confirm-text',body);text('confirm-ok',okLabel);confirmAction=action;
    dialog('confirm-modal',true);byID('confirm-cancel').focus();
  }
  function closeConfirm(){confirmAction=null;dialog('confirm-modal',false);}
  function devicesError(error) {
    if(error.code==='active_session_required') { closeDeviceEditor(); showTab('tab-home'); return; }
    if(classNames(byID('device-modal')).contains('show') && error.code!=='primary_device_required'){text('device-editor-error',t(error.code));return;}
    if(error.code==='primary_device_required' && devicesState.result){openConnections('primary_device_required');return;}
    text('connections-message',t(error.code));
  }
  function mutateDevice(operation,device,payload) {
    if(!canManageDevices()){devicesError({code:'primary_device_required'});return;}
    if(device && !registeredDevice(device.id)){devicesError({code:'device_not_found'});return;}
    var signature=operation+':'+(device?device.id:'')+':'+JSON.stringify(payload);
    var pending=devicesState.mutation;
    if(pending && pending.running)return;
    if(!pending || pending.signature!==signature) pending={signature:signature,id:api.requestID()};
    pending.running=true;devicesState.mutation=pending;payload.request_id=pending.id;
    var version=devicesState.version;
    setDeviceBusy(true);text(classNames(byID('device-modal')).contains('show')?'device-editor-error':'connections-message',t('saving_device'));
    devicesState.requests.push(api.request(operation,payload,function(error,result){
      if(version!==devicesState.version)return;
      pending.running=false;setDeviceBusy(false);
      if(error){devicesError(error);return;}
      devicesState.mutation=null;closeDeviceEditor();
      var before={};each((devicesState.result&&devicesState.result.devices)||[],function(d){before[d.id]=true;});
      devicesState.result=result;renderDevices();
      if(operation==='deviceCreate'){each(result.devices||[],function(d){if(!before[d.id] && !d.bound)showBindingCode(d);});}
      text('connections-message',t(operation==='deviceCreate'?'device_added':(operation==='devicePrimary'?'device_made_primary':'device_saved')));
    },device?device.id:null));
  }
  function setDeviceBusy(yes) {
    each(byID('device-editor').querySelectorAll('input,button'),function(element){element.disabled=yes;});
    each(byID('connections-list').querySelectorAll('button'),function(element){element.disabled=yes;});
    byID('add-device').disabled=yes;
  }
  var deviceIcons={
    mobile:'<rect x="6" y="2" width="12" height="20" rx="3"/><path d="M11 18h2"/>',
    tablet:'<rect x="4" y="3" width="16" height="18" rx="2.5"/><path d="M11 17.5h2"/>',
    pc:'<rect x="3" y="4" width="18" height="12" rx="2"/><path d="M12 16v4M8 20h8"/>',
    laptop:'<rect x="5" y="5" width="14" height="10" rx="1.5"/><path d="M3 18.5h18"/>',
    tv:'<rect x="2.5" y="6" width="19" height="12" rx="2"/><path d="M8 2.5 12 6l4-3.5M9 21h6"/>',
    other:'<rect x="3" y="13" width="18" height="7" rx="2"/><path d="M7 16.5h.01M11 16.5h.01M8.5 9.6a5 5 0 0 1 7 0M5.9 7a8.6 8.6 0 0 1 12.2 0"/>'
  };
  function deviceIcon(type,size){
    size=size||22;
    return '<svg width="'+size+'" height="'+size+'" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">'+(deviceIcons[type]||deviceIcons.mobile)+'</svg>';
  }
  each(document.querySelectorAll('[data-type-icon]'),function(span){span.innerHTML=deviceIcon(span.getAttribute('data-type-icon'),24);});
  var shownCode='';
  function showBindingCode(device){
    shownCode=device.binding_code||'';
    byID('code-icon').innerHTML=deviceIcon(device.device_type,28);
    text('code-title',t('code_title').replace('{name}',deviceTitle(device)));
    text('code-value',shownCode);text('code-status','');
    dialog('code-modal',true);byID('code-ok').focus();
  }
  function closeCode(){dialog('code-modal',false);shownCode='';}
  function deviceAction(parent,label,action,kind) {
    var button=document.createElement('button');button.type='button';button.className='dc-action'+(kind?' '+kind:'');
    button.textContent=t(label);button.addEventListener('click',action);parent.appendChild(button);return button;
  }
  function renderDevices() {
    var result=devicesState.result,list=byID('connections-list');list.textContent='';
    if(!result || (!state.connected && !state.accountOnly))return;
    var readOnly=state.accountOnly || result.read_only===true;
    var manager=!readOnly && canManageDevices(),devices=result.devices||[];
    text('devices-count',result.registered_devices+' / '+result.max_registered_devices);
    text('devices-allowed',t('devices_allowed_line').replace('{max}',result.max_registered_devices).replace('{used}',result.registered_devices));
    var slots=byID('devices-slots');slots.textContent='';
    for(var i=0;i<result.max_registered_devices && i<12;i++){var slot=document.createElement('span');slot.className='ds-slot'+(i<result.registered_devices?' used':'');slots.appendChild(slot);}
    text('devices-role-note',t(readOnly?accountOnlyKey('devices'):(manager?'primary_management_note':'secondary_management_note')));visible('devices-role-note',true);
    visible('add-device',manager && result.available_slots>0);
    visible('device-limit-note',manager && result.available_slots<=0);
    if(!manager)closeDeviceEditor();
    each(devices,function(device){
      var sessions=[];each(devicesState.connections||[],function(item){if(item.device_mac===device.device_mac)sessions.push(item);});
      var online=device.online || sessions.length>0;
      var card=document.createElement('article');card.className='device-card'+(device.current?' is-current':'');
      var main=document.createElement('div');main.className='dc-main';
      var icon=document.createElement('span');icon.className='dc-icon'+(device.device_role==='primary'?' primary':'');icon.setAttribute('aria-hidden','true');icon.innerHTML=deviceIcon(device.device_type);main.appendChild(icon);
      var body=document.createElement('div');body.className='dc-body';
      var name=document.createElement('strong');name.className='dc-name';name.textContent=deviceTitle(device);body.appendChild(name);
      var tags=document.createElement('span');tags.className='dc-tags';
      if(device.device_role==='primary' && device.name){var role=document.createElement('span');role.className='dc-tag primary';role.textContent=t('role_primary');tags.appendChild(role);}
      if(device.current){var cur=document.createElement('span');cur.className='dc-tag current';cur.textContent=t('current_device');tags.appendChild(cur);}
      var kind=document.createElement('span');kind.className='dc-tag';kind.textContent=t('type_'+(deviceIcons[device.device_type]?device.device_type:'mobile'));tags.appendChild(kind);
      if(device.bound){var mac=document.createElement('span');mac.className='dc-mac';mac.dir='ltr';mac.textContent=device.device_mac;tags.appendChild(mac);}
      body.appendChild(tags);main.appendChild(body);
      var status=document.createElement('span');
      if(device.bound){status.className='dc-status'+(online?' online':'');status.textContent=t(online?'status_online':'status_offline');}
      else{status.className='dc-status waiting';status.textContent=t('device_waiting');}
      main.appendChild(status);
      card.appendChild(main);
      if(!device.bound && device.binding_code){
        var codeRow=document.createElement('div');codeRow.className='dc-code';
        var codeLabel=document.createElement('span');codeLabel.textContent=t('binding_code');codeRow.appendChild(codeLabel);
        var codeValue=document.createElement('strong');codeValue.dir='ltr';codeValue.textContent=device.binding_code;codeRow.appendChild(codeValue);
        card.appendChild(codeRow);
      }
      if(sessions.length){
        var down=0,up=0;each(sessions,function(item){down+=Number(item.download_bytes||0);up+=Number(item.upload_bytes||0);});
        var usage=document.createElement('div');usage.className='dc-usage';
        each([['used_down_label','↓ '+bytes(down),'down'],['used_up_label','↑ '+bytes(up),'up']],function(row){var cell=document.createElement('span');cell.className='dc-use '+row[2];var label=document.createElement('span');label.className='dc-use-lbl';label.textContent=t(row[0]);var value=document.createElement('strong');value.className='dc-use-val';writeAmount(value,row[1]);cell.appendChild(label);cell.appendChild(value);usage.appendChild(cell);});
        var roleCell=document.createElement('span');roleCell.className='dc-use role';
        var roleLbl=document.createElement('span');roleLbl.className='dc-use-lbl';roleLbl.textContent=language==='bn'?'ভূমিকা':'ROLE';
        var roleVal=document.createElement('strong');roleVal.className='dc-use-val';roleVal.textContent=device.device_role==='primary'?(language==='bn'?'প্রধান':'Primary'):(language==='bn'?'সহায়ক':'Secondary');
        roleCell.appendChild(roleLbl);roleCell.appendChild(roleVal);usage.appendChild(roleCell);
        card.appendChild(usage);
      }
      if(manager){
        var actions=document.createElement('div');actions.className='dc-actions';
        if(!device.bound)deviceAction(actions,'show_binding_code',function(){showBindingCode(device);},'strong');
        deviceAction(actions,'rename_device',function(){deviceEditor(device);});
        if(device.bound && device.device_role!=='primary')deviceAction(actions,'make_primary',function(){askConfirm(t('make_primary_title').replace('{name}',deviceTitle(device)),t('confirm_make_primary'),t('make_primary'),function(){mutateDevice('devicePrimary',device,{});});},'strong');
        card.appendChild(actions);
      }
      list.appendChild(card);
    });
    if(!devices.length)appendMessage(list,t('no_registered_devices'));
    visible('connection-actions',manager && !!devicesState.connections && devicesState.connections.length>1);
  }
  function openConnections(message){
    showTab('tab-connections');
    if(!state.connected && !state.accountOnly){clearDevices();appendLoginRequired(byID('connections-list'),t('connections_login_required'));return;}
    if(devicesState.mutation && devicesState.mutation.running)return;
    devicesState.version++;var version=devicesState.version;
    each(devicesState.requests,function(handle){handle.cancel();});devicesState.requests=[];
    devicesState.result=null;devicesState.connections=null;devicesState.loading=true;connectionItems=[];
    byID('connections-list').textContent='';visible('connection-actions',false);
    text('connections-message',t('loading_connections'));
    devicesState.requests.push(api.request('devices',null,function(error,result){
      if(version!==devicesState.version || (!state.connected && !state.accountOnly))return;
      devicesState.loading=false;
      if(error){devicesError(error);return;}
      devicesState.result=result;setDeviceBusy(false);renderDevices();text('connections-message',message?t(message):'');
    }));
    if(state.connected && !state.accountOnly){
      devicesState.requests.push(api.request('connections',null,function(error,result){
        if(version!==devicesState.version || !state.connected)return;
        if(error){if(error.code==='active_session_required')devicesError(error);else {devicesState.connections=null;renderDevices();}return;}
        connectionItems=result.sessions||[];devicesState.connections=connectionItems;renderDevices();
      }));
    }
  }
  byID('add-device').addEventListener('click',function(){deviceEditor(null);});
  byID('cancel-device-edit').addEventListener('click',closeDeviceEditor);
  byID('close-device-edit').addEventListener('click',closeDeviceEditor);
  byID('device-modal').addEventListener('click',function(event){if(event.target===byID('device-modal') && !(devicesState.mutation&&devicesState.mutation.running))closeDeviceEditor();});
  byID('device-modal').addEventListener('keydown',function(event){if(event.keyCode===27 && !(devicesState.mutation&&devicesState.mutation.running))closeDeviceEditor();});
  byID('confirm-cancel').addEventListener('click',closeConfirm);
  byID('code-ok').addEventListener('click',closeCode);
  byID('code-copy').addEventListener('click',function(){copy(shownCode,'code-status');});
  byID('code-modal').addEventListener('click',function(event){if(event.target===byID('code-modal'))closeCode();});
  byID('code-modal').addEventListener('keydown',function(event){if(event.keyCode===27)closeCode();});
  byID('confirm-modal').addEventListener('click',function(event){if(event.target===byID('confirm-modal'))closeConfirm();});
  byID('confirm-modal').addEventListener('keydown',function(event){if(event.keyCode===27)closeConfirm();});
  byID('confirm-ok').addEventListener('click',function(){var action=confirmAction;closeConfirm();if(action)action();});
  byID('device-editor').addEventListener('submit',function(event){
    event.preventDefault();var name=byID('device-name').value.replace(/^\s+|\s+$/g,'');
    if(!name || name.replace(/[\uD800-\uDBFF][\uDC00-\uDFFF]/g,'_').length>80){text('device-editor-error',t('invalid_name'));byID('device-name').focus();return;}
    var type='mobile';each(document.getElementsByName('device-type'),function(radio){if(radio.checked)type=radio.value;});
    if(devicesState.editID){mutateDevice('deviceUpdate',{id:devicesState.editID},{name:name,device_type:type});return;}
    mutateDevice('deviceCreate',null,{name:name,device_type:type});
  });
  byID('disconnect-all').addEventListener('click',function(){disconnectScope('all','');});
  byID('connect-now').addEventListener('click',confirmConnection);
  byID('cancel-countdown').addEventListener('click',function(){state.countdownCancelled=true;window.clearTimeout(state.countdown);state.countdown=null;render();});
  var focusBeforeSettings;
  function settings(open) {
    var modal = byID('settings-modal');
    classNames(modal)[open ? 'add' : 'remove']('show');
    modal.setAttribute('aria-hidden', open ? 'false' : 'true');
    if (open) { focusBeforeSettings = document.activeElement; byID('close-settings').focus(); }
    else if (focusBeforeSettings) focusBeforeSettings.focus();
  }
  byID('login-form').addEventListener('submit', login);
  each([byID('voucher'),byID('username'),byID('password'),byID('binding-code')],function(input){input.addEventListener('input',credentialsChanged);input.addEventListener('change',credentialsChanged);});
  byID('mode-voucher').addEventListener('click', function () { setKind('voucher'); });
  byID('mode-customer').addEventListener('click', function () { setKind('customer'); });
  each(document.querySelectorAll('.guest-btn'),function(button){button.addEventListener('click',function(){
    var g=button.getAttribute('data-guest');
    if(g==='taafi'){showTab('tab-taafi');return;}
    if(g==='more'){showTab('tab-about');return;}
    showTab('tab-home');
    if(state.kind!==g)setKind(g);else syncGuestNav();
    var field=byID(g==='customer'?'username':'voucher');if(field&&!field.disabled&&window.innerWidth>820)field.focus();
  });});
  byID('btn-logout').addEventListener('click', logout);
  byID('btn-use-other-voucher').addEventListener('click', function () {
    showLogin();
  });
  byID('cancel-login').addEventListener('click', function () { cancelAttempt();byID('password').value='';resetBindingChallenge();notice(null); });
  each(document.querySelectorAll('[data-target],[data-view]'),function(button){button.addEventListener('click',function(){var target=button.getAttribute('data-target')||button.getAttribute('data-view');if(target==='tab-connections')openConnections();else showTab(target);if(button.id==='help-back-login'){var field=byID(state.kind==='customer'?'username':'voucher');if(field&&!field.disabled)field.focus();}});});
  each(document.querySelectorAll('.help-toggle'),function(button){button.addEventListener('click',function(){var expanded=button.getAttribute('aria-expanded')==='true';button.setAttribute('aria-expanded',String(!expanded));visible(button.getAttribute('aria-controls'),!expanded);});});
  byID('password-toggle').addEventListener('click',function(){var show=byID('password').type==='password';byID('password').type=show?'text':'password';byID('password-toggle').setAttribute('aria-pressed',show?'true':'false');byID('password-toggle').setAttribute('aria-label',t(show?'hide_password':'show_password'));});
  byID('settings-toggle').addEventListener('click', function () { settings(true); });
  byID('close-settings').addEventListener('click', function () { settings(false); });
  byID('settings-modal').addEventListener('click', function (event) { if (event.target === byID('settings-modal')) settings(false); });
  byID('settings-modal').addEventListener('keydown', function (event) {
    if (event.keyCode === 27) settings(false);
    if (event.keyCode === 9) {
      if (event.shiftKey && document.activeElement === byID('close-settings')) { event.preventDefault(); byID('lang-toggle').focus(); }
      else if (!event.shiftKey && document.activeElement === byID('lang-toggle')) { event.preventDefault(); byID('close-settings').focus(); }
    }
  });
  activate(byID('theme-toggle'), function () { theme = theme === 'dark' ? 'light' : 'dark'; applyTheme(); });
  activate(byID('palette-toggle'), function () { palette = palette === 'modern-indigo' ? 'emerald' : (palette === 'emerald' ? 'graphite-amber' : 'modern-indigo'); applyPalette(); });
  activate(byID('lang-toggle'), function () { language = language === 'bn' ? 'en' : 'bn'; applyLanguage(); });
  activate(byID('copy-mac'), function () { copy(byID('mac-display').textContent,'connections-message'); });
  activate(byID('more-copy-mac'), function () { copy(byID('more-mac-display').textContent,'more-copy-status'); });
  activate(byID('copy-wa'), function () {
    var wa = (presentation && presentation.support_whatsapp) ? presentation.support_whatsapp.replace(/[\s()-]+/g, '') : '';
    copy(wa,'contact-message');
  });
  var presentation=null;
  var audioPlayed=false;
  var audioFailed=false;
  function tryReminderAudio(){
    if(state.session || state.busy || !presentation || !presentation.reminder_enabled || !presentation.audio_url || audioPlayed || audioFailed)return;
    var audio=byID('reminder-audio');
    try {
      var promise=audio.play();
      if(promise&&promise.then)promise.then(function(){audioPlayed=true;visible('reminder-play',true);},function(){visible('reminder-play',true);});
      else visible('reminder-play',true);
    }catch(error){visible('reminder-play',true);}
  }
  byID('reminder-play').addEventListener('click',function(){
    var audio=byID('reminder-audio');
    if(!audio.paused){audio.pause();return;}
    audioPlayed=false;tryReminderAudio();
  });
  byID('reminder-audio').addEventListener('playing',function(){audioPlayed=true;byID('reminder-play').setAttribute('aria-pressed','true');byID('reminder-play').setAttribute('aria-label',language==='bn'?'অডিও থামান':'Pause audio');});
  function audioIdle(){byID('reminder-play').setAttribute('aria-pressed','false');byID('reminder-play').setAttribute('aria-label',language==='bn'?'বার্তা শুনুন':'Play verse');}
  byID('reminder-audio').addEventListener('pause',audioIdle);
  byID('reminder-audio').addEventListener('ended',audioIdle);
  byID('reminder-audio').addEventListener('error',function(){audioFailed=true;byID('reminder-play').disabled=true;});
  document.addEventListener('click',function(){if(presentation&&presentation.audio_autoplay)tryReminderAudio();});
  api.request('config',null,function(error,value){
    if(error)return;
    presentation=value;
    networkTitle(value.title);document.title=value.title;
    text('reminder-text',value.reminder_text);
    buildTicker();
    if(value.reminder_enabled&&value.audio_url){
      byID('reminder-audio').src=value.audio_url;byID('reminder-play').disabled=false;classNames(byID('login-reminder')).add('has-audio');
      if(value.audio_autoplay)tryReminderAudio();
    }
    if(value.theme && !storage('swPalette') && !queryParams.palette){
      palette = value.theme === 'graphite-amber' ? 'graphite-amber' : 'modern-indigo';
      applyPalette();
    }
    var waVal = (value.support_whatsapp || '').replace(/^\s+|\s+$/g, '');
    var emailVal = (value.support_email || '').replace(/^\s+|\s+$/g, '');
    if (waVal) text('contact-wa-text', waVal);
    if (emailVal) {
      text('contact-email-text', emailVal);
      var emailEl = byID('contact-email');
      if (emailEl) emailEl.setAttribute('href', 'mailto:' + emailVal);
    }
    visible('copy-wa', !!waVal);
    visible('contact-email', !!emailVal);
    visible('contact-group', !!(waVal || emailVal));
  });
  /* Reminder ticker (from the bash portal): one line scrolling sideways like a news ticker.
     The track holds the messages twice and the CSS animation moves it by exactly half its width,
     so the loop is seamless; the speed stays constant whatever the text length. */
  var TICKER_PX_PER_S=38;
  function tickerItems(){
    var items=[];
    if(presentation&&presentation.reminder_enabled&&presentation.reminder_text)items.push(presentation.reminder_text);
    else if(!presentation||presentation.reminder_enabled!==false)items.push(t('note_verse'));
    items.push(t('ticker_good'));items.push(t('ticker_shield'));
    return items;
  }
  function buildTicker(){
    var track=byID('ticker-track');if(!track)return;
    while(track.firstChild)track.removeChild(track.firstChild);
    var items=tickerItems();
    for(var r=0;r<2;r++)for(var i=0;i<items.length;i++){
      var item=document.createElement('span');item.className='ticker-item';item.textContent=items[i];
      if(r)item.setAttribute('aria-hidden','true');
      var sep=document.createElement('span');sep.className='ticker-sep';sep.setAttribute('aria-hidden','true');sep.textContent='\u25C6';
      track.appendChild(item);track.appendChild(sep);
    }
    timeTicker();
  }
  var lastTickerSecs = 0;
  function timeTicker(){
    if (state.connected || (document.body && (' ' + document.body.className + ' ').indexOf(' has-session ') !== -1)) return;
    var track=byID('ticker-track');if(!track||!track.offsetWidth)return;
    var secs=Math.max(10,Math.round(track.offsetWidth/2/TICKER_PX_PER_S));
    if (secs === lastTickerSecs && classNames(track).contains('is-running')) return;
    lastTickerSecs = secs;
    track.style.webkitAnimationDuration=secs+'s';track.style.animationDuration=secs+'s';
    classNames(track).remove('is-running');void track.offsetWidth;classNames(track).add('is-running');
  }
  var tickerTimer=null;
  window.addEventListener('resize',function(){clearTimeout(tickerTimer);tickerTimer=setTimeout(timeTicker,250);});
  setTimeout(timeTicker,700);setTimeout(timeTicker,2500);
  var vInput = byID('voucher'), uInput = byID('username');
  if (vInput) vInput.setAttribute('autocapitalize', 'none');
  if (uInput) uInput.setAttribute('autocapitalize', 'none');
  applyTheme(); applyPalette(); applyLanguage(); setKind('voucher'); render();
  if (queryParams.tab) {
    var initialTab = queryParams.tab.indexOf('tab-') === 0 ? queryParams.tab : ('tab-' + queryParams.tab);
    if (byID(initialTab)) {
      if (initialTab === 'tab-connections') openConnections();
      else showTab(initialTab);
    }
  }
  busy(true); notice('msg_auth', false);
  var initialVersion = state.version;
  state.request = api.request('known', null, function (error, result) {
    if (initialVersion !== state.version) return;
    state.request = null;
    if (error) { busy(false); notice(error.code, true); if (presentation && presentation.audio_autoplay) tryReminderAudio(); return; }
    state.device_mac = result.device_mac || '';
    text('mac-display', result.device_mac || '—'); text('more-mac-display', result.device_mac || '—');
    api.request('status', null, function (err, status) {
      if (initialVersion !== state.version) return;
      busy(false);
      if (!err && status && status.connected && status.session) {
        admitted(status.session);
      } else if (!err && status && status.read_only && status.session && status.session.kind === 'customer') {
        enterAccountOnly(status.session);
      } else if (result.known) {
        resume();
      } else {
        notice(null);
        if (presentation && presentation.audio_autoplay) tryReminderAudio();
      }
    });
  });
})();
