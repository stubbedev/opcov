<?php

use App\Http\Controllers\OrderController;
use Illuminate\Support\Facades\Route;

Route::get('/api/orders', [OrderController::class, 'index']);

\App\Support\Routes::register($elsewhere);
