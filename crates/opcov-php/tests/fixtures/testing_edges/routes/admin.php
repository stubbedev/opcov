<?php

use App\Http\Controllers\AdminController;
use Illuminate\Support\Facades\Route;

Route::get('/dashboard', [AdminController::class, 'dashboard'])->name('dashboard');

Route::group(['prefix' => 'settings', 'as' => 'settings.'], function () {
    Route::get('/', [AdminController::class, 'settings'])->name('index');
});
