<?php

use App\Services\CsvExporter;
use App\Services\Exporter;
use Illuminate\Foundation\Application;

return Application::configure(basePath: dirname(__DIR__))
    ->withBindings([
        Exporter::class => CsvExporter::class,
    ])
    ->withSingletons([
        'exports' => CsvExporter::class,
    ])
    ->create();
