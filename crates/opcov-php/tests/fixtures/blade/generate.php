<?php

[$script, $vendor, $mode, $template, $islands] = $argv + [null, null, null, null, null];

require $vendor.'/autoload.php';

error_reporting(E_ALL & ~E_DEPRECATED);

use Illuminate\Config\Repository;
use Illuminate\Events\Dispatcher;
use Illuminate\Filesystem\Filesystem;
use Illuminate\Foundation\Application;
use Illuminate\Support\Facades\Blade;
use Illuminate\Support\Facades\Facade;
use Illuminate\View\Compilers\BladeCompiler;
use Illuminate\View\Engines\EngineResolver;
use Illuminate\View\Factory;
use Illuminate\View\FileViewFinder;

$fixtures = __DIR__;
$base = sys_get_temp_dir().'/opcov-blade-'.getmypid();
@mkdir($base.'/app', 0777, true);
file_put_contents($base.'/composer.json', json_encode(['autoload' => ['psr-4' => ['App\\' => 'app/']]]));

require $fixtures.'/classes.php';

$app = new Application($base);
Facade::setFacadeApplication($app);
$files = new Filesystem;
$app->instance('files', $files);
$app->instance('config', new Repository(['view' => ['compiled' => $base.'/compiled'], 'livewire' => ['inject_morph_markers' => true, 'smart_wire_keys' => true]]));
$factory = new Factory(new EngineResolver, new FileViewFinder($files, [$fixtures.'/views']), new Dispatcher($app));
$app->instance(\Illuminate\Contracts\View\Factory::class, $factory);
$app->instance('view', $factory);

$compiler = new BladeCompiler($files, $base.'/compiled');
$app->instance('blade.compiler', $compiler);
$app->alias('blade.compiler', BladeCompiler::class);

$compiler->component('dynamic-component', \Illuminate\View\DynamicComponent::class);
$compiler->component('App\\View\\Components\\Alert', 'notice');
$compiler->componentNamespace('Vendor\\Package\\Components', 'pkg');
$compiler->anonymousComponentPath($fixtures.'/kit', 'kit');
$compiler->directive('datetime', fn ($expression) => "<?php echo ($expression)->format('m/d/Y H:i'); ?>");
$compiler->if('admin', fn () => true);
$compiler->aliasComponent('components.panel', 'box');
$compiler->aliasInclude('partials.card', 'card');
$compiler->component('A\\B', 'hash-tiny');
$compiler->component('A\\Bcde', 'hash-small');
$compiler->component('Ab\\Cdefghijk', 'hash-medium');
foreach (array_combine(['hash-mid', 'hash-long', 'hash-huge'], file($fixtures.'/hash_names.txt', FILE_IGNORE_NEW_LINES)) as $alias => $class) {
    $compiler->component($class, $alias);
}

if ($mode === 'livewire') {
    $app->singleton(\Livewire\Mechanisms\ExtendBlade\DeterministicBladeKeys::class);
    $app->instance('livewire.compiler', new \Livewire\Compiler\Compiler(new \Livewire\Compiler\CacheManager($base.'/livewire')));
    Blade::directive('livewireScripts', [\Livewire\Mechanisms\FrontendAssets\FrontendAssets::class, 'livewireScripts']);
    Blade::directive('livewireScriptConfig', [\Livewire\Mechanisms\FrontendAssets\FrontendAssets::class, 'livewireScriptConfig']);
    Blade::directive('livewireStyles', [\Livewire\Mechanisms\FrontendAssets\FrontendAssets::class, 'livewireStyles']);
    Blade::directive('this', fn () => "window.Livewire.find('{{ \$_instance->getId() }}')");
    $compiler->precompiler(function ($value) use ($compiler) {
        app(\Livewire\Mechanisms\ExtendBlade\DeterministicBladeKeys::class)->hookIntoCompile($compiler, $value);

        return $value;
    });
    $compiler->precompiler(new \Livewire\Mechanisms\CompileLivewireTags\LivewireTagPrecompiler);
    Blade::directive('livewire', [\Livewire\Mechanisms\RenderComponent::class, 'livewire']);
    \Livewire\Features\SupportMorphAwareBladeCompilation\SupportMorphAwareBladeCompilation::provide();
    \Livewire\Features\SupportCompiledWireKeys\SupportCompiledWireKeys::provide();
    \Livewire\Features\SupportScriptsAndAssets\SupportScriptsAndAssets::provide();
    \Livewire\Features\SupportTeleporting\SupportTeleporting::provide();
    Blade::directive('persist', fn ($expression) => '<?php app("livewire")->forceAssetInjection(); ?><div x-persist="<?php echo e('.$expression.'); ?>">');
    Blade::directive('endpersist', fn ($expression) => '</div>');
    \Livewire\Features\SupportEntangle\SupportEntangle::provide();
    \Livewire\Features\SupportIslands\SupportIslands::provide();
}

echo $compiler->compileString(file_get_contents($template));

if ($islands !== null) {
    @mkdir($islands, 0777, true);
    foreach (glob($base.'/livewire/islands/*.blade.php') ?: [] as $island) {
        copy($island, $islands.'/'.basename($island));
    }
}

$files->deleteDirectory($base);
