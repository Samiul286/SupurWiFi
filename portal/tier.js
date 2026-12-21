/* Capability-based enhancement. Presentation and API remain shared. ES5. */
(function () {
  'use strict';
  var modern=false,probe;
  try {
    if(window.CSS && window.CSS.supports && window.CSS.supports('color','var(--sw-probe)')) {
      probe=document.createElement('div');
      /* Assign individual CSSOM properties (never cssText) so strict CSP style-src 'self' allows it. */
      probe.style.position='absolute';
      probe.style.visibility='hidden';
      probe.style.display='flex';
      probe.style.flexDirection='column';
      probe.style.rowGap='1px';
      probe.style.padding='0';
      probe.style.border='0';
      probe.appendChild(document.createElement('div'));
      probe.appendChild(document.createElement('div'));
      document.documentElement.appendChild(probe);
      modern=probe.scrollHeight===1;
    }
  } catch(error) { modern=false; }
  if(probe && probe.parentNode)probe.parentNode.removeChild(probe);
  /* Force only the conservative tier for compatibility QA. */
  if(/(?:^|[?&])tier=legacy(?:&|$)/.test(window.location.search))modern=false;
  document.documentElement.setAttribute('data-tier',modern?'modern':'legacy');
})();
