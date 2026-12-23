<?php

use App\Http\Controllers\Back\UserController;
use Illuminate\Support\Facades\Route;

Route::resource('users', UserController::class)->only(['index', 'show']);
