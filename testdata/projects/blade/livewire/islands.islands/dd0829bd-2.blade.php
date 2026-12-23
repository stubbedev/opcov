<?php
use App\Models\Report;
use App\Support\Formatter;
?>
@use('App\Models\Chart')

<?php
// Extract runtime "with" parameter if provided (overrides everything)
if (isset($__runtimeWith) && is_array($__runtimeWith) && !empty($__runtimeWith)) {
    extract($__runtimeWith, EXTR_OVERWRITE);
}
?>
<?php if (isset($__placeholder)) { echo $__placeholder; return; } ?>


            <em>{{ $this->nested() }}</em>
        