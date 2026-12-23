<?php echo $__env->make('partials.header', array_diff_key(get_defined_vars(), ['__data' => 1, '__path' => 1]))->render(); ?>
<?php echo $__env->make('partials.nav', ['active' => $page->slug()], array_diff_key(get_defined_vars(), ['__data' => 1, '__path' => 1]))->render(); ?>
<?php if ($__env->exists('partials.optional', ['x' => 1])) echo $__env->make('partials.optional', ['x' => 1], array_diff_key(get_defined_vars(), ['__data' => 1, '__path' => 1]))->render(); ?>
<?php echo $__env->renderWhen($user->isAdmin(), 'partials.admin', ['user' => $user], array_diff_key(get_defined_vars(), ['__data' => 1, '__path' => 1])); ?>
<?php echo $__env->renderUnless($hidden, 'partials.visible', array_diff_key(get_defined_vars(), ['__data' => 1, '__path' => 1])); ?>
<?php echo $__env->first(['custom.footer', 'partials.footer'], ['year' => 2026], array_diff_key(get_defined_vars(), ['__data' => 1, '__path' => 1]))->render(); ?>
<?php echo $__env->make('partials.isolated', ['only' => true])->render(); ?>
<?php echo $__env->renderEach('partials.item', $items, 'item', 'partials.empty'); ?>
<?php echo $__env->renderEach('partials.row', $rows, 'row', 'raw|<p>None</p>'); ?>
<?php $metrics = app('App\Services\MetricsService'); ?>
<?php $clock = app(App\Support\Clock::class); ?>
<?php echo e($metrics->monthlyRevenue()); ?>

<?php use \App\Models\Flight; ?>
<?php use \App\Models\Flight as FlightModel; ?>
<?php use function \App\Helpers\format_currency; ?>
<?php use const \App\Constants\MAX; ?>
<?php use \App\Models\{Flight, Airport}; ?>
<?php echo json_encode($data, 15, 512) ?>
<?php echo json_encode($data, JSON_PRETTY_PRINT, 512) ?>
<?php echo \Illuminate\Support\Js::from($config)->toHtml() ?>
<span class="<?php echo \Illuminate\Support\Arr::toCssClasses(['p-4', 'font-bold' => $isActive]); ?>"></span>
<span style="<?php echo \Illuminate\Support\Arr::toCssStyles(['background-color: red', 'font-weight: bold' => $isActive]) ?>"></span>
<form>
    <?php echo csrf_field(); ?>
    <?php echo method_field('PUT'); ?>
</form>
<?php echo app('Illuminate\Foundation\Vite')(['resources/css/app.css', 'resources/js/app.js']); ?>
<?php echo app('Illuminate\Foundation\Vite')->reactRefresh(); ?>
<?php echo app('translator')->get('messages.welcome'); ?>
<?php $__env->startTranslation(['key' => 'value']); ?>
translated
<?php echo $__env->renderTranslation(); ?>
<?php echo app('translator')->choice('messages.apples', 10); ?>
<?php dd($debug); ?>
<?php dump($debug, $more); ?>
<?php $attributes ??= new \Illuminate\View\ComponentAttributeBag;

$__newAttributes = [];
$__propNames = \Illuminate\View\ComponentAttributeBag::extractPropNames((['type' => 'info', 'message']));

foreach ($attributes->all() as $__key => $__value) {
    if (in_array($__key, $__propNames)) {
        $$__key = $$__key ?? $__value;
    } else {
        $__newAttributes[$__key] = $__value;
    }
}

$attributes = new \Illuminate\View\ComponentAttributeBag($__newAttributes);

unset($__propNames);
unset($__newAttributes);

foreach (array_filter((['type' => 'info', 'message']), 'is_string', ARRAY_FILTER_USE_KEY) as $__key => $__value) {
    $$__key = $$__key ?? $__value;
}

$__defined_vars = get_defined_vars();

foreach ($attributes->all() as $__key => $__value) {
    if (array_key_exists($__key, $__defined_vars)) unset($$__key);
}

unset($__defined_vars, $__key, $__value); ?>
<?php foreach ((['color' => 'gray']) as $__key => $__value) {
    $__consumeVariable = is_string($__key) ? $__key : $__value;
    $$__consumeVariable = is_string($__key) ? $__env->getConsumableComponentData($__key, $__value) : $__env->getConsumableComponentData($__value);
} ?>
<?php unset($temporary); ?>
<?php $__env->startComponent('components.legacy', ['title' => 'Legacy']); ?>
    <?php $__env->slot('footer'); ?>
        Footer
    <?php $__env->endSlot(); ?>
    Body
<?php echo $__env->renderComponent(); ?>
<?php $__env->startComponentFirst(['custom.alert', 'components.alert']); ?>
    first
<?php echo $__env->renderComponent(); ?>
<?php $__env->startTranslation(); ?>
untranslated
<?php echo $__env->renderTranslation(); ?>
