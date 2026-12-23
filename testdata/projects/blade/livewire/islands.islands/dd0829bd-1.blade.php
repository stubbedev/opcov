<?php
use App\Models\Report;
use App\Support\Formatter;
?>
@use('App\Models\Chart')

<?php
// Extract directive's "with" parameter (overrides component properties)
$__islandScope = (function($name = null, $token = null, $lazy = false, $defer = false, $always = false, $skip = false, $with = []) {
    return $with;
})(name: 'revenue', lazy: true);
if (!empty($__islandScope)) {
    extract($__islandScope, EXTR_OVERWRITE);
}

// Extract runtime "with" parameter if provided (overrides everything)
if (isset($__runtimeWith) && is_array($__runtimeWith) && !empty($__runtimeWith)) {
    extract($__runtimeWith, EXTR_OVERWRITE);
}
?>

        <?php if (isset($__placeholder)) { ob_start(); } if (isset($__placeholder)): ?>
            Loading revenue...
        <?php endif; if (isset($__placeholder)) { echo ob_get_clean(); return; } ?>
        <span>{{ $this->revenue() }}</span>
        @island(token: 'dd0829bd-2')
    