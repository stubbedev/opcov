<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        Schema::create('clients', function (Blueprint $table) {
            $table->id();
            $table->string('name');
            $table->boolean('active');
        });
        Schema::create('users', function (Blueprint $table) {
            $table->id();
        });
        Schema::create('teams', function (Blueprint $table) {
            $table->id();
            $table->softDeletes();
        });
        Schema::create('archives', fn (Blueprint $table) => $table->id());
        Schema::create('batches', function (Blueprint $table) {
            $table->id();
        });
        Schema::create('folders', function (Blueprint $table) {
            $table->id();
        });
        Schema::create('categories', function (Blueprint $table) {
            $table->id();
        });
        Schema::create('people', function (Blueprint $table) {
            $table->id();
        });
    }
};
