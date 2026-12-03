/* ============================================================
   LYCEUM CONNECT — photos
   The stock (Unsplash) headshots that used to live here were
   sample data and have been removed. Pages show a person's own
   photo_url when one is on record, otherwise gradient + initials.
   window.lcPhoto is kept (returning '') so any older caller that
   still includes this script degrades to the initials avatar.
   ============================================================ */
(function () {
  'use strict';
  window.lcPhoto = function () { return ''; };
})();
