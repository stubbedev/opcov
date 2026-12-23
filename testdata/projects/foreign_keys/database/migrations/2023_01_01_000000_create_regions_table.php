<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        Schema::create('regions', function (Blueprint $table) {
            $table->id();
        });
        Schema::create('offices', function (Blueprint $table) {
            $table->id();
            $table->unsignedBigInteger('region_id');
        });
    }
};
