<?php

use App\Http\Controllers\ProfileController;
use Illuminate\Support\Facades\Route;

Route::get('/provided', [ProfileController::class, 'provided'])->name('provided');
