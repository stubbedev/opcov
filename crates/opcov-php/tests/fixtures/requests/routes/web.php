<?php

use App\Http\Controllers\Modern\ArticleController;
use App\Http\Controllers\UserController;
use App\Http\Controllers\Modern\InvokedController;
use App\Http\Controllers\Modern\PhotoController;
use App\Http\Controllers\Modern\ProfileController;
use App\Http\Controllers\Modern\TaggedController;
use App\Http\Controllers\Modern\GroupedController;
use App\Http\Controllers\Modern\StringController;
use Illuminate\Support\Facades\Route;

Route::get('/articles', [ArticleController::class, 'index']);
Route::get('/invoked', InvokedController::class);
Route::post('/string', 'App\Http\Controllers\Modern\StringController@store');
Route::controller(GroupedController::class)->group(function () {
    Route::get('/grouped', 'show');
});
Route::resource('photos', PhotoController::class)->except(['destroy']);
Route::apiSingleton('profile', ProfileController::class);
Route::apiResources(['tags' => TaggedController::class], ['only' => ['index']]);
Route::view('/welcome', 'welcome');
Route::post('/users', [UserController::class, 'store']);
Route::put('/users', [UserController::class, 'update']);
