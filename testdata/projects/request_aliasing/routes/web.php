<?php

use App\Http\Controllers\ProfileController;
use Illuminate\Support\Facades\Route;

Route::get('/profile', [ProfileController::class, 'show'])->name('profile.show');
Route::get('/settings', [ProfileController::class, 'settings'])->name('profile.settings');
